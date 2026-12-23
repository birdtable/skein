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
