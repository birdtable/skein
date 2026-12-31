//go:build cgo

package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A told is one thing the Engine is told of an agent: the round's sight of
// it, a ledger line, a hook's event or its session's process ending, at its
// time.
type told struct {
	at    time.Time
	sight *spec.AgentState
	line  []byte
	event *spec.SpoolEvent
	exit  *spec.AgentState // its Agent and Session alone
}

// give tells w t.
func give(t *testing.T, w *Writer, t1 told) {
	t.Helper()
	var err error
	switch {
	case t1.sight != nil:
		err = w.PutAgentState(t.Context(), *t1.sight)
	case t1.line != nil:
		err = w.RecordLine(t.Context(), "acme", t1.line)
	case t1.exit != nil:
		err = w.EndSession(t.Context(), "acme", t1.exit.Agent, t1.exit.Session, t1.at)
	default:
		err = w.PutEvent(t.Context(), *t1.event, nil)
	}
	if err != nil {
		t.Fatal(err)
	}
}

// lifeStream is a made-up fleet's lives, from seed: four agents on one
// machine, each seen by the round now and then, started, resumed, parked and
// closed by the ledger, its sessions started and ended by its hooks, and
// their processes ending, each at its own time in the last hours.
func lifeStream(seed uint64, now time.Time) []told {
	r := rand.New(rand.NewPCG(seed, seed^0x5012)) //nolint:gosec // a made-up stream, the same for a seed
	var out []told
	used := map[time.Time]bool{}
	when := func() time.Time {
		for {
			at := rowTime(now.Add(-time.Duration(r.Int64N(int64(4 * time.Hour)))))
			if !used[at] {
				used[at] = true
				return at
			}
		}
	}
	states := []string{spec.AgentRunning, spec.AgentParked, spec.AgentStopped}
	actions := []string{spec.LedgerStarted, spec.LedgerResumed, spec.LedgerAdopted, spec.LedgerParked, spec.LedgerClosed, spec.LedgerQueued}
	for i := range 90 {
		agent := fmt.Sprintf("builder-%d", r.IntN(4))
		session := fmt.Sprintf("s-%s-%d", agent, r.IntN(3))
		at := when()
		switch r.IntN(4) {
		case 0:
			a := spec.AgentState{Project: "acme", Agent: agent, Machine: "box", State: states[r.IntN(len(states))],
				Launcher: "tmux", Since: at.Add(-time.Duration(r.IntN(10)) * time.Minute), Seen: at}
			if a.State != spec.AgentStopped {
				a.Session = session
			}
			if a.State == spec.AgentParked && r.IntN(2) == 0 {
				a.Wake = at.Add(time.Hour)
			}
			out = append(out, told{at: at, sight: &a})
		case 1:
			b, _ := json.Marshal(map[string]any{"project": "acme", "machine": "box", "agent": agent, "session": session, //nolint:errchkjson // a map of strings and a time
				"action": actions[r.IntN(len(actions))], "at": at, "reason": fmt.Sprint("line ", i)})
			out = append(out, told{at: at, line: b})
		case 2:
			out = append(out, told{at: at, exit: &spec.AgentState{Agent: agent, Session: session}})
		default:
			kind := spec.SpoolSessionStart
			if r.IntN(2) == 0 {
				kind = spec.SpoolSessionEnd
			}
			e := spec.SpoolEvent{ID: fmt.Sprintf("e%03d", i), TS: at, Project: "acme", Agent: agent, Session: session,
				Kind: kind, Src: "hook", Machine: "box"}
			out = append(out, told{at: at, event: &e})
		}
	}
	return out
}

// shuffled is stream in an order of seed's, each told one to three times,
// as a hook sends again, an unsent file comes in late and a round reads
// what a command did before the command's line is written.
func shuffled(seed uint64, stream []told) []told {
	r := rand.New(rand.NewPCG(seed, seed^0x4923)) //nolint:gosec // a made-up order, the same for a seed
	var out []told
	for _, t1 := range stream {
		for range 1 + r.IntN(3) {
			out = append(out, t1)
		}
	}
	r.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	return out
}

// Each agent's agent_state row is the fold of what the Engine was told of
// it, whatever the order it came in and however often: a fleet's database
// given a recorded stream shuffled, with repeats, holds every agent's row
// as a fresh one given the same stream once, in its order, and the marks
// kept in memory fold to the row the database holds.
//
// What it costs when this fails: an agent reads as running after its park,
// or as stopped while it runs, because a line, a hook's event or a round's
// sight came late, twice or before what it followed.
func TestAgentStateIsTheFoldOfWhatTheEngineWasTold(t *testing.T) {
	t.Parallel()
	now := time.Now()
	for seed := range uint64(6) {
		t.Run(fmt.Sprint("seed ", seed), func(t *testing.T) {
			t.Parallel()
			stream := lifeStream(seed, now)
			fresh := fleetWriter(t)
			inOrder := slices.Clone(stream)
			slices.SortFunc(inOrder, func(a, b told) int { return a.at.Compare(b.at) })
			for _, t1 := range inOrder {
				give(t, fresh, t1)
			}
			kept := fleetWriter(t)
			for _, t1 := range shuffled(seed, stream) {
				give(t, kept, t1)
			}
			want := states(t, fresh, "acme")
			got := states(t, kept, "acme")
			if len(want) == 0 {
				t.Fatal("the fresh fleet holds no row to compare")
			}
			if !slices.EqualFunc(got, want, same) {
				t.Errorf("given shuffled with repeats:\n%+v\nwant, as given once in order:\n%+v", got, want)
			}
			for _, row := range got {
				folded, ok := kept.moves.of("acme", row.Agent).marks.Row()
				folded.Project, folded.Agent = row.Project, row.Agent
				if !ok || !same(folded, row) {
					t.Errorf("%s's marks fold to %+v %v, and its row is %+v", row.Agent, folded, ok, row)
				}
			}
		})
	}
}

// A fleet's writer opened again, after the Engine restarts or an idle
// database closes, takes each agent's row as the mark it was, so what it is
// told next moves the row from there, as one writer told everything would.
//
// What it costs when this fails: after a restart, a late line of a park
// that came before it stops the agent, or a new start is lost.
func TestAReopenedFleetFoldsFromTheRowsItHolds(t *testing.T) {
	t.Parallel()
	now := time.Now()
	stream := lifeStream(9, now)
	slices.SortFunc(stream, func(a, b told) int { return a.at.Compare(b.at) })
	// after the reopen, only lines and hooks' events: none names a launcher,
	// so they move a row only from the one the reopened writer holds
	half := len(stream) / 2
	stream = append(stream[:half:half], slices.DeleteFunc(slices.Clone(stream[half:]), func(t1 told) bool { return t1.sight != nil })...)
	one := fleetWriter(t)
	for _, t1 := range stream {
		give(t, one, t1)
	}
	d := paths.Dirs{State: isolate.TempDir(t)}
	w, err := OpenFleetWriter(t.Context(), d, "acme")
	if err != nil {
		t.Fatal(err)
	}
	for _, t1 := range stream[:half] {
		give(t, w, t1)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	w, err = OpenFleetWriter(t.Context(), d, "acme")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	for _, t1 := range stream[half:] {
		give(t, w, t1)
	}
	if got, want := states(t, w, "acme"), states(t, one, "acme"); !slices.EqualFunc(got, want, same) {
		t.Errorf("reopened halfway:\n%+v\nwant, as one writer told everything:\n%+v", got, want)
	}
}

// A session's process ending stops the agent that ran in it, at once and
// with no round between, whether a crash or a kill ended it: the end of a
// session the agent has left, or of a parked agent's, moves nothing, and an
// end told twice is one.
//
// What it costs when this fails: an agent that crashed reads as running,
// and holds its place under the cap, until the next round; or a parked one
// loses the session its next start resumes.
func TestASessionsProcessEndingStopsItsAgent(t *testing.T) {
	t.Parallel()
	at := rowTime(time.Now().Add(-time.Hour))
	later := at.Add(time.Minute)
	for name, c := range map[string]struct {
		was     string
		session string // the one whose process ended
		want    string
		left    string // the row's session after
		since   time.Time
	}{
		"it ran":             {was: spec.AgentRunning, session: "s1", want: spec.AgentStopped, since: later},
		"in another session": {was: spec.AgentRunning, session: "s0", want: spec.AgentRunning, left: "s1", since: at},
		"it was parked":      {was: spec.AgentParked, session: "s1", want: spec.AgentParked, left: "s1", since: at},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := fleetWriter(t)
			if err := w.PutAgentState(t.Context(), spec.AgentState{Project: "acme", Agent: "builder-1", Machine: "box", State: c.was,
				Session: "s1", Launcher: "tmux", Since: at, Seen: at}); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if err := w.EndSession(t.Context(), "acme", "builder-1", c.session, later); err != nil {
					t.Fatal(err)
				}
			}
			got := states(t, w, "acme")
			if len(got) != 1 || got[0].State != c.want || got[0].Session != c.left || !got[0].Since.Equal(c.since) {
				t.Errorf("after the end of %s: %+v, want %s in session %q since %s", c.session, got, c.want, c.left, c.since)
			}
		})
	}
}

// An end that names no fleet, agent, session or time is refused, and
// writes nothing.
func TestAnEndThatNamesNoSessionIsRefused(t *testing.T) {
	t.Parallel()
	w := fleetWriter(t)
	now := time.Now()
	for _, c := range []struct {
		project, agent, session string
		at                      time.Time
	}{{"", "hub", "s1", now}, {"acme", "", "s1", now}, {"acme", "hub", "", now}, {"acme", "hub", "s1", time.Time{}}} {
		if err := w.EndSession(t.Context(), c.project, c.agent, c.session, c.at); !errors.Is(err, spec.ErrRefusedRow) {
			t.Errorf("%+v: %v, want spec.ErrRefusedRow", c, err)
		}
	}
}

// A mark is kept only with its row: a move whose batch rolled back, made
// again alone, writes the row, and one refused with its write moves nothing
// then or later.
//
// What it costs when this fails: a park or a crash committed beside a write
// that was refused leaves its agent reading as running, or an agent reads
// as stopped by a line the record never took.
func TestARolledBackMoveIsMadeAgain(t *testing.T) {
	t.Parallel()
	at := rowTime(time.Now().Add(-time.Hour))
	w := fleetWriter(t)
	for _, agent := range []string{"builder-1", "builder-2"} {
		if err := w.PutAgentState(t.Context(), spec.AgentState{Project: "acme", Agent: agent, Machine: "box", State: spec.AgentRunning,
			Session: "s1", Launcher: "tmux", Since: at, Seen: at}); err != nil {
			t.Fatal(err)
		}
	}
	refused := errors.New("refused")
	parked := func(agent string, then error) job {
		over := spec.AgentState{Project: "acme", Agent: agent, Machine: "box", State: spec.AgentRunning, Session: "s1", Launcher: "tmux", Since: at, Seen: at}
		to := over
		to.State, to.Since = spec.AgentParked, at.Add(time.Minute)
		wr, _, err := w.changeWrite(spec.AgentChange{State: spec.AgentStateChange{To: to, Over: &over}})
		if err != nil {
			t.Fatal(err)
		}
		return job{err: make(chan error, 1), w: func(ctx context.Context, tx *sql.Tx) error {
			return errors.Join(wr(ctx, tx), then)
		}}
	}
	batch := []job{parked("builder-1", nil), parked("builder-2", refused)}
	w.commitWrites(batch)
	if err := <-batch[0].err; err != nil {
		t.Fatalf("the park made again alone: %v", err)
	}
	if err := <-batch[1].err; !errors.Is(err, refused) {
		t.Fatalf("the park whose write was refused: %v", err)
	}
	seen := at.Add(2 * time.Minute)
	if err := w.EndSession(t.Context(), "acme", "builder-2", "s0", seen); err != nil { // moves nothing, and folds its marks again
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, a := range states(t, w, "acme") {
		got[a.Agent] = a.State
	}
	if got["builder-1"] != spec.AgentParked || got["builder-2"] != spec.AgentRunning {
		t.Errorf("after a park made again and one refused: %v, want builder-1 parked and builder-2 running", got)
	}
}
