package observe_test

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/proc"
	runclaude "github.com/birdtable/skein/internal/adapters/runtime/claude"
	"github.com/birdtable/skein/internal/adapters/runtime/claude/transcript"
	"github.com/birdtable/skein/internal/app/agentrows"
	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/app/observe"
	observed "github.com/birdtable/skein/internal/app/observe/contract"
	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/heldfake"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/tooling/readtest"
	"github.com/birdtable/skein/internal/view/read"
)

// The agent each situation is about: acme's on-demand builder, which the
// made-up machine holds no record, binding or transcript of.
const (
	subject = "builder-3"
	session = "55555555-5555-4555-8555-555555555555"
	livePID = 4400
	deadPID = 4999
	// otherPID is a second running process of the subject's.
	otherPID = 4401
	started  = "Wed Oct 21 11:30:00 2026"
)

// folder is the subject's worktree, as acme's roster places it.
var folder = readtest.Folder(subject) //nolint:gochecknoglobals // a fixed value the tests read

// The view reads transcripts and record files through what the binary
// wires (cmd/internal/wire/wire_transcript.go, wire_claude.go).
func init() { //nolint:gochecknoinits // registry: wired once, as cmd/skein wires it
	spec.RegisterTranscripts(transcript.Reader{})
	spec.RegisterSessionFiles(runclaude.SessionFiles{})
}

type answer struct {
	state contract.State
	why   string
}

// noStart is the view's reason where the ledger says nothing of a session.
const noStart = "the fleet's history holds no start of it, so whether it stood down cleanly is not known"

// A situation is what the machine holds of the subject.
type situation struct {
	name string
	// files are session records by file name, written as they are.
	files map[string]string
	// pid and source make a binding, none for pid 0.
	pid    int
	source string
	// ledger is the actions the run ledger holds, in order, each for reason,
	// "made up" for "".
	ledger []string
	reason string
	// held is why skein-engine holds its start on this machine, "" for no hold.
	held string
	// transcript is its session's transcript, "" for none.
	transcript string
	want       answer
	// note is what is said beside the state, "" for nothing.
	note string
	// ago is how long ago the ledger's first line was, an hour for 0.
	ago time.Duration
	// pane is what the fleet's last round heard of its pane in the run the
	// ledger's first line began, nil for none, and rowsDown why no row was read.
	pane     *observe.Pane
	rowsDown error
	// untrusted is the root of its folder that no home trusts.
	untrusted string
}

// begun is when the ledger's first line was written.
func (s situation) begun() time.Time { return readtest.Now.Add(-cmp.Or(s.ago, time.Hour)) }

// row is the subject's row as the round of s left it.
func (s situation) row() *spec.ShownPane {
	if s.pane == nil {
		return nil
	}
	return observe.ShownPane(s.pane.Hold, s.pane.Err, s.begun())
}

func record(pid int, status string) string {
	return fmt.Sprintf(`{"pid":%d,"procStart":%q,"sessionId":%q,"cwd":%q,"name":%q,"status":%q,"startedAt":1792580000000,"statusUpdatedAt":1792586880000,"version":"2.1.304","kind":"interactive"}`,
		pid, started, session, folder, subject, status)
}

// TestStatusAndTheViewAgree holds status's and the view's state and reason
// for each situation an agent can be in to one answer.
//
// What it costs when this fails: status and the app say different things
// of one agent, and neither can be trusted.
func TestStatusAndTheViewAgree(t *testing.T) { //nolint:paralleltest // serial: left as main has it, its cases share what init wires
	for _, s := range []situation{ //nolint:paralleltest // serial: as its test
		{name: "live",
			files: map[string]string{"4400.json": record(livePID, "busy")}, ledger: []string{ledger.Started},
			want: answer{contract.Working, ""}},
		{name: "idle",
			files: map[string]string{"4400.json": record(livePID, "idle")}, ledger: []string{ledger.Started},
			want: answer{contract.Idle, ""}},
		{name: "dead record",
			files: map[string]string{"4999.json": record(deadPID, "busy")},
			want:  answer{contract.Unknown, "its last session has ended, and " + noStart}},
		{name: "dead record, its run ended clean", // B-616
			files: map[string]string{"4999.json": record(deadPID, "busy")}, ledger: []string{ledger.Started, ledger.Closed},
			want: answer{contract.Exited, ""}},
		{name: "dead record, its run never closed",
			files: map[string]string{"4999.json": record(deadPID, "busy")}, ledger: []string{ledger.Started},
			pane: &observe.Pane{Hold: spec.Holding{Is: spec.HoldGone, Exit: new(1)}},
			want: answer{contract.StoppedUnexpectedly, ""}},
		{name: "bound with no record, running",
			pid:  livePID,
			want: answer{contract.Unknown, "no session record was read, and its bound session 55555555 may still run as pid 4400"}},
		{name: "bound with no record, running, its last run ended clean", // the ledger's last word is not the running session's (B-614)
			pid: livePID, ledger: []string{ledger.Started, ledger.Closed},
			want: answer{contract.Unknown, "no session record was read, and its bound session 55555555 may still run as pid 4400"}},
		{name: "bound with no record, gone",
			pid:  deadPID, // B-617
			want: answer{contract.Unknown, "no live session, and " + noStart}},
		{name: "no record",
			want: answer{contract.NotStarted, ""}},
		{name: "adopted down",
			pid: deadPID, source: bound.SourceAdopt, ledger: []string{ledger.Adopted}, note: plan.AdoptedDown,
			want: answer{contract.Exited, ""}},
		{name: "several records",
			files: map[string]string{"4400.json": record(livePID, "busy"), "4401.json": record(otherPID, "idle")},
			want:  answer{contract.Unknown, "2 sessions match this agent"}},
		{name: "unreadable record",
			files: map[string]string{"4400.json": "not a record"},
			want:  answer{contract.Unknown, "1 session record here could not be read, and may be this agent's"}},
	} {
		t.Run(s.name, func(t *testing.T) {
			status, view, notes := s.said(t)
			if got := (answer{status.State, status.Why}); got != s.want {
				t.Errorf("status says %+v, want %+v", got, s.want)
			}
			if view != s.want {
				t.Errorf("the view says %+v, want %+v", view, s.want)
			}
			if got := strings.Join(notes, "; "); got != s.note {
				t.Errorf("the view notes %q, want %q", got, s.note)
			}
		})
	}
}

// said is what status and the view say of the subject on a machine that holds
// s, and the view's notes.
func (s situation) said(t *testing.T) (status contract.Derived, view answer, notes []string) {
	t.Helper()
	cfg := readtest.Config(t)
	d := paths.Dirs{State: cfg.Dirs.State}
	sessions := filepath.Join(cfg.ClaudeDir, "sessions")
	for name, body := range s.files {
		if err := os.WriteFile(filepath.Join(sessions, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	table := readtest.Table()
	for _, pid := range []int{livePID, otherPID} {
		table[pid] = proc.Proc{PID: pid, PPID: 1, Name: "claude", Start: started}
	}
	cfg.Procs = func() (proc.Table, error) { return table, nil }
	if s.pid != 0 {
		pid := s.pid
		if err := bound.Write(t.Context(), d, bound.Binding{Schema: 1, Project: "acme", Agent: subject, SessionID: session, Cwd: folder, PID: &pid, PIDStart: started, Source: s.source}); err != nil {
			t.Fatal(err)
		}
	}
	for i, action := range s.ledger {
		l := ledger.Line{Schema: 1, At: s.begun().Add(time.Duration(i) * time.Minute), Project: "acme", Agent: subject, Action: action, Reason: cmp.Or(s.reason, "made up")}
		if err := ledger.Append(d, l); err != nil {
			t.Fatal(err)
		}
	}
	alive := func(pid int, start string) spec.Tri {
		if table.Alive(pid, start) {
			return spec.Yes
		}
		return spec.No
	}
	if s.transcript != "" {
		dir := readtest.Transcripts(cfg.ClaudeDir, subject)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, session+".jsonl"), []byte(s.transcript), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cfg.HeldStarts = s.heldStarts(t).HeldStarts
	cfg.Untrusted = func(context.Context, string) string { return s.untrusted }
	cfg.Shown = func(ctx context.Context, project string) ([]spec.AgentShown, error) {
		if s.rowsDown != nil {
			return nil, s.rowsDown
		}
		return readtest.Paned(subject, s.row())(ctx, project)
	}
	view, notes = viewSays(t, cfg)
	return s.statusSays(t, d, sessions, alive), view, notes
}

// heldStarts is skein-engine's held starts of s, asked as the app asks them.
func (s situation) heldStarts(t *testing.T) engineHolds {
	t.Helper()
	q := &heldfake.Queue{}
	if s.held != "" {
		if err := q.HoldStart(t.Context(), spec.HostQueued{Project: "acme", Machine: agentrows.Machine(), Agent: subject, Reason: s.held}); err != nil {
			t.Fatal(err)
		}
	}
	return engineHolds{q}
}

type engineHolds struct{ q *heldfake.Queue }

func (e engineHolds) open(string) spec.EngineHostQueue { return e.q }

func (e engineHolds) HeldStarts(ctx context.Context, project string) ([]spec.HostQueued, error) {
	return e.q.HeldStarts(ctx, project, agentrows.Machine())
}

// statusSays gathers the subject as status's report does, derives it, and
// takes its pane from its row and then the hold on its start as status does.
func (s situation) statusSays(t *testing.T, d paths.Dirs, sessions string, alive spec.Liveness) contract.Derived {
	t.Helper()
	reads, err := runclaude.Records{Dir: sessions}.Sessions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	cands, unbound := observe.Candidates(t.Context(), bound.Read, d, "acme", []observed.Member{{Name: subject, Dir: folder}})
	lines, _, ledgerErr := ledger.Read(d, "acme")
	p := observe.Match(reads, cands).Living(func(rd spec.SessionRead) spec.Tri { return observe.Alive(rd, alive) })
	mine := p.Found[subject]
	in := observed.Agent{Binding: cands[0].Binding, BindingErr: unbound[subject], Records: mine, LedgerRead: ledgerErr == nil,
		Untrusted: func() string { return s.untrusted }}
	if in.LedgerRead {
		in.Ran, in.Clean = ledger.Ended(lines, subject)
	}
	if len(mine) == 1 {
		in.Alive = observe.Alive(mine[0], alive)
	}
	ans := observe.Derive(in, p, alive)
	var from time.Time
	if ans.Unended {
		from = spec.LedgerLastStart(lines, subject)
	}
	got := observe.ByPane(ans.Derived, from, func() observed.PaneRow {
		last, err := readtest.LastRound(nil)
		return observed.PaneRow{Pane: s.row(), Unread: s.rowsDown, Last: last, LastUnread: err, Now: readtest.Now, Grace: observed.BootGrace}
	})
	said := string(got.State)
	statusread.ReadHeld(t.Context(), true, s.heldStarts(t).open, d.State, "acme").Mark(subject, ans.Gone, &said, &got.Why, &got.Note)
	observe.MarkQueued(d, "acme", []string{subject}, func(name *string) (string, bool, *string, *string, *string) {
		return *name, ans.Gone, &said, &got.Why, &got.Note
	})
	got.State = contract.State(said)
	return got
}

// viewSays is the subject's state and reason in the view's live snapshot,
// and its notes.
func viewSays(t *testing.T, cfg read.Config) (answer, []string) {
	t.Helper()
	s, err := read.New(cfg).Snapshot(context.Background(), "acme", time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range s.Agents {
		if a.Name == subject {
			return answer{contract.State(a.State), a.Why}, a.Annotate
		}
	}
	t.Fatalf("the view's snapshot has no %s", subject)
	return answer{}, nil
}
