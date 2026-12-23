package forgecalls_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/forgecalls"
	"github.com/birdtable/skein/internal/domain/hourshare"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// locks is a spec.Locker that gives every lock, or err, and counts those let go.
type locks struct {
	err         error
	taken, left int
}

func (l *locks) Lock(string, time.Duration) (spec.Held, error) {
	if l.err != nil {
		return nil, l.err
	}
	l.taken++
	return l, nil
}

func (l *locks) Release() error { l.left++; return nil }

// machine is one machine's creates: its clock, which a wait moves on, and what ran, waited
// and was said.
type machine struct {
	d     forgecalls.Deps
	cli   *fakeCLI
	now   time.Time
	waits []time.Duration
	warn  bytes.Buffer
	sent  []spec.SpoolEvent
}

func newMachine(t *testing.T, l spec.Locker) *machine {
	t.Helper()
	m := &machine{cli: &fakeCLI{create: true}, now: time.Date(2026, 12, 6, 3, 0, 0, 0, time.UTC)}
	m.d = forgecalls.Deps{CLI: m.cli, Dirs: paths.Dirs{State: isolate.TempDir(t)}, Locker: l, Warn: &m.warn, Now: func() time.Time { return m.now },
		Append: func(_ context.Context, _ paths.Dirs, e spec.SpoolEvent) error { m.sent = append(m.sent, e); return nil },
		Wait: func(_ context.Context, long time.Duration) error {
			if long > 0 {
				m.waits, m.now = append(m.waits, long), m.now.Add(long)
			}
			return nil
		}}
	return m
}

// create is a comment made by agent of project, and its exit status.
func (m *machine) create(t *testing.T, project, agent string) int {
	t.Helper()
	code, err := forgecalls.Run(t.Context(), m.d, forgecalls.Caller{Project: project, Agent: agent}, []string{"pr", "comment", "1"})
	if err != nil {
		t.Fatal(err)
	}
	return code
}

// Creates of two fleets asked for at once go a second apart, the second told nothing of so
// short a wait, and a call that makes nothing takes no turn.
//
// What it costs when this fails: every fleet comments at once, and GitHub refuses the
// login's creates while both of its quotas show room.
func TestTheFleetsCreatesTakeTurns(t *testing.T) {
	t.Parallel()
	l := &locks{}
	m := newMachine(t, l)
	for _, fleet := range []string{"acme", "tidy"} {
		if code := m.create(t, fleet, "hub"); code != 0 {
			t.Fatalf("%s's create: exit %d: %s", fleet, code, m.warn.String())
		}
	}
	if !slices.Equal(m.waits, []time.Duration{forgecalls.CreateGap}) || len(m.cli.ran) != 2 || m.warn.Len() != 0 {
		t.Errorf("waits %v, %d ran, said %q; want the second a second later and nothing said", m.waits, len(m.cli.ran), m.warn.String())
	}
	m.cli.create = false
	if code := m.create(t, "acme", "hub"); code != 0 || len(m.waits) != 1 || l.taken != 2 || l.left != 2 {
		t.Errorf("a read: exit %d, waits %v, %d turns taken and %d let go", code, m.waits, l.taken, l.left)
	}
}

// With the hour's creates made, the next is not run: it is refused, naming when it goes
// through, and recorded as a refusal; once the oldest is an hour old it runs.
//
// What it costs when this fails: the fleets go on making what GitHub refuses, and the
// refusals stretch on for everyone on the login.
func TestACreatePastTheHoursIsRefusedWithItsTime(t *testing.T) {
	t.Parallel()
	m := newMachine(t, &locks{})
	dir := filepath.Join(m.d.Dirs.State, paths.MachineScope)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	first := m.now.Add(-30 * time.Minute)
	var b strings.Builder
	for i := range forgecalls.CreatesAnHour {
		b.WriteString(first.Add(time.Duration(i)*time.Second).Format(time.RFC3339Nano) + "\n")
	}
	if err := os.WriteFile(filepath.Join(dir, "forge-creates"), []byte(b.String()+"not a time\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code := m.create(t, "acme", "hub"); code != 1 || len(m.cli.ran) != 0 {
		t.Fatalf("exit %d, %d ran: want it refused and not run", code, len(m.cli.ran))
	}
	at := first.Add(time.Hour + time.Minute).Local().Format("15:04")
	if said := m.warn.String(); !strings.Contains(said, "every turn until "+at) || !strings.Contains(said, "nothing was made") {
		t.Errorf("said %q, want the time %s", said, at)
	}
	if len(m.sent) != 1 || m.sent[0].Kind != event.GuardDecision || m.sent[0].Str("guard") != hourshare.Creates {
		t.Errorf("recorded %+v, want one refusal", m.sent)
	}
	m.now = first.Add(time.Hour + time.Second)
	if code := m.create(t, "acme", "hub"); code != 0 || len(m.cli.ran) != 1 {
		t.Errorf("an hour after the first: exit %d, %d ran", code, len(m.cli.ran))
	}
}

// A create whose turn can't be kept, with no lock or one not given, runs and says that it
// was not spaced (R9).
//
// What it costs when this fails: a stuck lock file stops every agent's comments.
func TestACreateWithNoTurnToTakeStillRuns(t *testing.T) {
	t.Parallel()
	for name, l := range map[string]spec.Locker{"no locker": nil, "a lock not given": &locks{err: errors.New("busy")}} {
		m := newMachine(t, l)
		if code := m.create(t, "acme", "hub"); code != 0 || len(m.cli.ran) != 1 || !strings.Contains(m.warn.String(), "is not spaced") {
			t.Errorf("%s: exit %d, %d ran, said %q", name, code, len(m.cli.ran), m.warn.String())
		}
	}
}

// A create GitHub refuses for its limit is sent again after a minute with the same text,
// the agent told once and shown the last run's words alone. Meanwhile another fleet's
// create waits as well.
//
// What it costs when this fails: a comment is lost while both quotas show room, and its
// agent, which may not try by itself, stops there.
func TestACreateRefusedForTheLimitIsSentAgain(t *testing.T) {
	t.Parallel()
	m := newMachine(t, &locks{})
	var out bytes.Buffer
	m.d.In, m.d.Out = strings.NewReader("the text"), &out
	m.cli.tries = []spec.ForgeTry{{Code: 1, Refused: true, Out: []byte("{}"), Err: []byte("secondary rate limit\n")}, {Out: []byte("https://example.com/1\n")}}
	start := m.now
	if code := m.create(t, "acme", "hub"); code != 0 || out.String() != "https://example.com/1\n" {
		t.Fatalf("exit %d, wrote %q: %s", code, out.String(), m.warn.String())
	}
	if !slices.Equal(m.cli.ins, []string{"the text", "the text"}) || !slices.Equal(m.waits, []time.Duration{forgecalls.RefusedWait}) {
		t.Errorf("given %q after waits of %v; want the text twice, a minute apart", m.cli.ins, m.waits)
	}
	if said := m.warn.String(); strings.Count(said, "skein: ") != 1 || !strings.Contains(said, "sends it again in 1m0s") || strings.Contains(said, "secondary") {
		t.Errorf("said %q, want the one line", said)
	}

	// a refusal is every fleet's: one asked for in its minute waits it out
	m.now, m.waits, m.cli.tries = start.Add(20*time.Second), nil, nil
	if err := os.Remove(filepath.Join(m.d.Dirs.State, paths.MachineScope, "forge-creates")); err != nil {
		t.Fatal(err)
	}
	if code := m.create(t, "tidy", "lead"); code != 0 || !slices.Equal(m.waits, []time.Duration{40 * time.Second}) {
		t.Errorf("tidy's in the same minute: exit %d, waits %v, want 40s", code, m.waits)
	}
}

// Refused again, the create fails with its own exit and words and the time to send it
// after, and so does one whose first run left no time to wait. A failure that is no
// limit's is never sent again. The waits and the second run fit in two minutes.
//
// What it costs when this fails: an agent's shell ends the call as it waits, and nobody
// knows whether the comment was made; or a failed create is made twice.
func TestACreateIsSentAgainOnceAndInTime(t *testing.T) {
	t.Parallel()
	refused := spec.ForgeTry{Code: 1, Refused: true, Err: []byte("secondary rate limit\n")}
	m := newMachine(t, &locks{})
	m.cli.tries = []spec.ForgeTry{refused, refused}
	start := m.now
	if code := m.create(t, "acme", "hub"); code != 1 || len(m.cli.ran) != 2 {
		t.Fatalf("exit %d after %d runs, want 1 after 2", code, len(m.cli.ran))
	}
	at := start.Add(2 * forgecalls.RefusedWait).Local().Format("15:04:05")
	if said := m.warn.String(); !strings.Contains(said, "secondary rate limit") || !strings.Contains(said, "nothing was made: send it again after "+at) {
		t.Errorf("said %q, want GitHub's words and %s", said, at)
	}
	if whole := m.now.Sub(start) + m.cli.limits[1]; whole >= 2*time.Minute {
		t.Errorf("the waits and the second run take up to %s", whole)
	}

	m = newMachine(t, &locks{})
	m.cli.tries = []spec.ForgeTry{{Code: 1, Err: []byte("not found\n")}}
	if code := m.create(t, "acme", "hub"); code != 1 || len(m.cli.ran) != 1 || len(m.waits) != 0 {
		t.Errorf("a failure of another kind: exit %d, %d runs, waits %v", code, len(m.cli.ran), m.waits)
	}
}
