package process

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// probedDB is a fleet's database that keeps probe states, messages, timers
// and ledger lines in memory.
type probedDB struct {
	timedDB
	states   map[string]spec.ProbeState
	messages []spec.HostMessage
	ledger   []string
}

func (d *probedDB) PutProbe(_ context.Context, _ string, s spec.ProbeState) error {
	d.states[s.Name] = s
	return nil
}

func (d *probedDB) Probes(context.Context, string) ([]spec.ProbeState, error) {
	var out []spec.ProbeState
	for _, s := range d.states {
		out = append(out, s)
	}
	return out, nil
}

func (d *probedDB) PutMessage(_ context.Context, m spec.HostMessage) error {
	d.messages = append(d.messages, m)
	return nil
}

func (d *probedDB) Head(context.Context, string) (spec.Head, error) { return spec.Head{}, nil }

func (d *probedDB) Append(_ context.Context, line []byte) (spec.Head, error) {
	d.ledger = append(d.ledger, string(line))
	return spec.Head{}, nil
}

// posted is an inbox that keeps what is put into it, or refuses.
type posted struct {
	notes  []string
	refuse error
}

func (p *posted) Post(_ context.Context, _, _, agent string, n spec.InboxNote) error {
	if p.refuse != nil {
		return p.refuse
	}
	p.notes = append(p.notes, agent+": "+n.Text)
	return nil
}

func (p *posted) Pending(string, string, string) (int, error) { return len(p.notes), nil }

// probed is one owned fleet, acme, with the probe disk of ten minutes, its
// run answering what result holds and counting itself.
type probed struct {
	db     *probedDB
	inbox  *posted
	result spec.ProbeResult
	runs   int
	now    time.Time
	config Config
}

func newProbed() *probed {
	p := &probed{db: &probedDB{states: map[string]spec.ProbeState{}}, inbox: &posted{}, now: time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)}
	p.config = Config{Machine: "box", State: "/state",
		Inbox: func(spec.InboxRows) spec.Inbox { return p.inbox },
		Probes: func(string) ([]spec.Probe, error) {
			return []spec.Probe{{Name: "disk", Argv: []string{"check-disk", "/"}, Agent: "hub", Every: 10 * time.Minute}}, nil
		},
		ProbeRun: func(context.Context, spec.ProbeCmd) spec.ProbeResult { p.runs++; return p.result },
		ProbeLine: func(_ spec.Head, _, _, action string, _ time.Time, reason string) ([]byte, error) {
			return []byte(action + " " + reason), nil
		},
	}
	return p
}

// engine is a fresh engine over the same database, as after a restart.
func (p *probed) engine() *prober {
	fl := NewFleets(func() time.Time { return p.now })
	fl.owned["acme"] = spec.EngineFleet{Name: "acme"}
	fl.dbs["acme"] = p.db
	return newProber(fl, p.config, func() time.Time { return p.now })
}

// after moves the clock on and runs what is due, the run ending as r.
func (p *probed) after(t *testing.T, e *prober, d time.Duration, r spec.ProbeResult) time.Duration {
	t.Helper()
	p.now, p.result = p.now.Add(d), r
	return e.round(t.Context())
}

// passed, failed and unread are a run of each outcome.
func passed() spec.ProbeResult { return spec.ProbeResult{Outcome: spec.ProbePassed} }

func failed() spec.ProbeResult {
	return spec.ProbeResult{Outcome: spec.ProbeFailed, Code: 2, Output: "disk full"}
}

func unread() spec.ProbeResult {
	return spec.ProbeResult{Outcome: spec.ProbeUnread, Why: "timed out"}
}

// Test: a probe that passes puts nothing in any inbox, and one that fails
// tells its agent once for as long as it fails, a changed exit code and an
// unread run included; the next pass re-arms it.
//
// What it costs when this fails: a passing check spends a turn, or a failing
// one wakes its agent every interval.
func TestAFailingProbeTellsItsAgentOnce(t *testing.T) {
	t.Parallel()
	p := newProbed()
	e := p.engine()
	p.after(t, e, 0, passed())
	p.after(t, e, 10*time.Minute, passed())
	if len(p.inbox.notes) != 0 || len(p.db.ledger) != 0 {
		t.Fatalf("a passing probe told %v and wrote %v, want nothing", p.inbox.notes, p.db.ledger)
	}
	p.after(t, e, 10*time.Minute, failed())
	want := "hub: probe disk (check-disk /) exited 2 at 09:20Z, and says nothing more until it has passed. Its output:\ndisk full"
	if strings.Join(p.inbox.notes, "|") != want {
		t.Fatalf("told %q, want %q", p.inbox.notes, want)
	}
	p.after(t, e, 10*time.Minute, failed())
	p.after(t, e, 10*time.Minute, unread())
	p.after(t, e, 10*time.Minute, spec.ProbeResult{Outcome: spec.ProbeFailed, Code: 7})
	if len(p.inbox.notes) != 1 {
		t.Fatalf("one episode told %d times: %q", len(p.inbox.notes), p.inbox.notes)
	}
	p.after(t, e, 10*time.Minute, passed())
	p.after(t, e, 10*time.Minute, failed())
	if len(p.inbox.notes) != 2 {
		t.Errorf("a failure after a pass told %d times in all, want 2", len(p.inbox.notes))
	}
	if got := strings.Join(p.db.ledger, "; "); got != "probe.failed disk exited 2; probe.unread disk: timed out; probe.failed disk exited 2" {
		t.Errorf("the ledger: %s", got)
	}
}

// Test: a probe runs once each Every by the record, so an engine started
// again neither repeats a run nor tells a failure told before.
//
// What it costs when this fails: every restart wakes an agent again.
func TestARestartKeepsAProbesDueTime(t *testing.T) {
	t.Parallel()
	p := newProbed()
	p.after(t, p.engine(), 0, failed())
	if wait := p.after(t, p.engine(), 4*time.Minute, failed()); p.runs != 1 || wait != time.Minute {
		t.Errorf("4m after a run of a 10m probe: %d runs and a wait of %s, want 1 run and the loop's longest wait, 1m", p.runs, wait)
	}
	if wait := p.after(t, p.engine(), 5*time.Minute+30*time.Second, failed()); p.runs != 1 || wait != 30*time.Second {
		t.Errorf("30s before it is due: %d runs, wait %s", p.runs, wait)
	}
	p.after(t, p.engine(), 30*time.Second, failed())
	if p.runs != 2 || len(p.inbox.notes) != 1 {
		t.Errorf("once due: %d runs and %d notes, want 2 and 1", p.runs, len(p.inbox.notes))
	}
}

// Test: a failure whose note could not be put is told by the next run.
func TestAProbesUndeliveredFailureIsToldNextRun(t *testing.T) {
	t.Parallel()
	p := newProbed()
	e := p.engine()
	p.inbox.refuse = errors.New("inbox full")
	p.after(t, e, 0, failed())
	p.inbox.refuse = nil
	p.after(t, e, 10*time.Minute, failed())
	p.after(t, e, 10*time.Minute, failed())
	if len(p.inbox.notes) != 1 {
		t.Errorf("told %d times, want once, by the run after the refusal", len(p.inbox.notes))
	}
}

// Test: a failure with more output than a note holds is told, with the end
// of the output, and each failure told wakes its agent once.
//
// What it costs when this fails: the inbox refuses the note on every run, or
// a parked agent reads of the failure only at its next start.
func TestALongFailureFitsItsNoteAndWakesItsAgent(t *testing.T) {
	t.Parallel()
	p := newProbed()
	var woke []string
	p.config.Wake = func(_ context.Context, f spec.EngineFleet, agent string) error {
		woke = append(woke, f.Name+"/"+agent)
		return nil
	}
	e := p.engine()
	long := spec.ProbeResult{Outcome: spec.ProbeFailed, Code: 1, Output: strings.Repeat("é line\n", 500) + "the end"}
	p.after(t, e, 0, long)
	p.after(t, e, 10*time.Minute, long)
	e.waking.Wait()
	if len(p.inbox.notes) != 1 {
		t.Fatalf("told %d times, want once", len(p.inbox.notes))
	}
	note := strings.TrimPrefix(p.inbox.notes[0], "hub: ")
	if len(note) > spec.InboxMaxText || !strings.HasSuffix(note, "the end") || !utf8.ValidString(note) {
		t.Errorf("a note of %d bytes, want at most %d, ending as the output does:\n%s", len(note), spec.InboxMaxText, note)
	}
	if strings.Join(woke, " ") != "acme/hub" {
		t.Errorf("woke %v, want acme/hub once", woke)
	}
}

// A probe of an owned fleet keeps the engine up, and so does a machine.toml
// whose probes can't be read; a fleet with none, or an engine that runs no
// probe, does not.
//
// What it costs when this fails: the engine stops by itself on a quiet
// machine, its probes stop with it, and a full disk tells nobody.
func TestAProbeKeepsTheEngineUp(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		change func(*Config)
		want   string
	}{
		"a probe":  {func(*Config) {}, "acme's probe disk runs every 10m0s"},
		"none":     {func(c *Config) { c.Probes = func(string) ([]spec.Probe, error) { return nil, nil } }, ""},
		"none run": {func(c *Config) { c.ProbeRun = nil }, ""},
		"not read": {func(c *Config) { c.Probes = func(string) ([]spec.Probe, error) { return nil, errors.New("no key") } }, "what needs the Engine could not be read: acme's probes: no key"},
	} {
		p := newProbed()
		p.config.Databases = needs{}
		c.change(&p.config)
		if got := heldUp(t.Context(), []reasonToStay{p.engine().f.probesNeed(p.config)}); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}
