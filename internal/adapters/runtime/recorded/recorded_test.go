package recorded

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/birdtable/go-testkit"
	"github.com/birdtable/skein/internal/adapters/runtime/runtimetest"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// TestMain keeps the run's environment out of the tests: only make's
// switches pass, and the tests have a HOME of their own.
func TestMain(m *testing.M) {
	code, err := testkit.Main(m, testkit.Keep("SKEIN_GOLDEN", "SKEIN_SCREENS", "SKEIN_BENCH", "SKEIN_R7_ROSTER"), testkit.SelfOnPath("skein"))
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}

// platform is a recorded runtime for a made-up vendor's cloud agent, its
// events two sessions, one of which could not be read.
func platform() *Recorded {
	return &Recorded{Platform: "acme-cloud", Read: func(context.Context) ([]spec.SessionRead, error) {
		return []spec.SessionRead{
			{Record: spec.Session{SessionID: "s-1", Status: spec.StatusBusy}},
			{Path: "s-2", Err: errors.New("a torn event")},
		}, nil
	}}
}

// #2331: a start and a resume of a hosted platform are refusals that name
// the platform and the path its runs take, never a command line, and
// building one runs nothing, since there is nothing to run.
//
// What it costs when this fails: a launcher is handed a command line for a
// platform skein cannot start, and runs whatever it says.
func TestRecordedRefusesToStart(t *testing.T) {
	t.Parallel()
	r := platform()
	sid, err := spec.NewSessionID()
	if err != nil {
		t.Fatal(err)
	}
	s := spec.StartSpec{Project: "acme", Agent: "builder-2", SessionID: sid, Prompt: "Read your card."}
	start, startErr := r.Start(s)
	resume, resumeErr := r.Resume(spec.SessionRef{Runtime: Name, ID: "s-1"}, s)
	for _, c := range []struct {
		call string
		cmd  spec.Command
		err  error
	}{{"Start", start, startErr}, {"Resume", resume, resumeErr}} {
		if len(c.cmd.Argv) > 0 || c.err == nil {
			t.Errorf("%s: %q, %v, want a refusal and no command line", c.call, c.cmd.Argv, c.err)
			continue
		}
		for _, want := range []string{"acme-cloud", "skein record or a source"} {
			if !strings.Contains(c.err.Error(), want) {
				t.Errorf("%s's refusal %q does not name %q", c.call, c.err, want)
			}
		}
	}
}

// #2331: the declaration validates with status on and every other
// capability off, each refusal carrying its declared reason, as the
// contract every runtime adapter runs (#2318) holds it; the older set
// holds status alone, and plan says redaction at the tool call is off.
//
// What it costs when this fails: plan and doctor read a guard as held on a
// platform where no hook of skein's runs, and leave its runs unguarded
// without saying so.
func TestRecordedDeclaresEveryGuardOff(t *testing.T) {
	t.Parallel()
	r := platform()
	d := Declared()
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
	for c, e := range d {
		if (c == spec.CapStatus) != (e.State == spec.CapOn) {
			t.Errorf("%s is %s: only status is on", c, e.State)
		}
	}
	if caps := r.Caps(); len(caps) != 1 || !caps.Has(spec.CapStatus) {
		t.Errorf("Caps is %v, want status alone", caps)
	}
	if w := spec.OutputRewriteOff(r.Name(), r.Caps()); !strings.Contains(w, Name) {
		t.Errorf("plan's output-rewrite warning is %q, want one naming %s", w, Name)
	}
	start := func() error { _, err := r.Start(spec.StartSpec{Agent: "builder-2"}); return err }
	resume := func() error {
		_, err := r.Resume(spec.SessionRef{Runtime: Name, ID: "s-1"}, spec.StartSpec{})
		return err
	}
	standDown := func() error {
		return r.StandDown(context.Background(), spec.SessionRef{Runtime: Name, ID: "s-1"}, "n-1")
	}
	held := func(c spec.Capability) runtimetest.Fixture { return func() error { return r.Held(c) } }
	fixtures := map[spec.Capability]runtimetest.Fixture{
		spec.CapStatus: func() error {
			reads, err := r.Sessions(context.Background())
			if err != nil || len(reads) == 0 {
				return errors.New("no recorded session was read")
			}
			return nil
		},
		spec.CapSessionID: start, spec.CapResume: resume, spec.CapBrief: start,
		spec.CapBriefAfterCompact: start, spec.CapContextControl: start, spec.CapStrictMCP: start,
		spec.CapWakeIdle: standDown, spec.CapStopBlock: standDown,
	}
	for _, c := range spec.Capabilities {
		if fixtures[c] == nil {
			fixtures[c] = held(c)
		}
	}
	// the recorded events are a stream the platform feeds: a session read from
	// them says its own state, and it is read from no hook of skein's
	ladder := func() (spec.StatusRung, error) {
		reads, err := r.Sessions(context.Background())
		if err != nil || len(reads) == 0 || reads[0].Err != nil || reads[0].Record.Status == "" {
			return "", errors.New("no recorded session said its state")
		}
		return spec.RungStream, nil
	}
	runtimetest.Caps(t, runtimetest.CapsCase{Runtime: Name, Declared: d, Fixtures: fixtures, Ladder: []runtimetest.RungFixture{ladder}})
	if err := r.Held(spec.CapStatus); err != nil {
		t.Errorf("Held(status): %v, want held", err)
	}
	if err := r.Held("teleport"); err == nil {
		t.Error("Held of no capability was not refused")
	}
}

// The rest of the port's promises that a runtime which runs nothing can
// keep: Detect errors rather than give no version, a stand-down is
// refused and nothing is typed (it has no way to type), the recorded
// events keep an unreadable one as unread, and with none wired Sessions is
// an error, never an empty list (R5).
func TestRecordedKeepsTheRestOfThePort(t *testing.T) {
	t.Parallel()
	r := platform()
	if info, err := r.Detect(context.Background()); err == nil || info.Version != "" {
		t.Errorf("Detect: %+v, %v, want an error", info, err)
	}
	if err := r.StandDown(context.Background(), spec.SessionRef{Runtime: Name, ID: "s-1"}, "n-1"); err == nil || !strings.Contains(err.Error(), "acme-cloud") {
		t.Errorf("StandDown: %v, want a refusal naming the platform", err)
	}
	reads, err := r.Sessions(context.Background())
	if err != nil || len(reads) != 2 || reads[1].Err == nil {
		t.Errorf("Sessions: %d readings, %v, want two with the torn one unread", len(reads), err)
	}
	if _, err := (&Recorded{Platform: "acme-cloud"}).Sessions(context.Background()); !errors.Is(err, ErrNotWired) {
		t.Errorf("Sessions with nothing wired: %v, want ErrNotWired", err)
	}
	down := &Recorded{Read: func(context.Context) ([]spec.SessionRead, error) { return nil, errors.New("the source is down") }}
	if _, err := down.Sessions(context.Background()); err == nil || !strings.Contains(err.Error(), "the recorded runtime's recorded events: the source is down") {
		t.Errorf("Sessions with the source down: %v", err)
	}
	if r.Name() != "recorded" {
		t.Errorf("Name is %q", r.Name())
	}
}
