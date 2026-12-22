package plan

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	fakelauncher "github.com/birdtable/skein/internal/adapters/launcher/fake"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// unfinished is a launcher whose start fails once its session runs, or, with
// none, before there is one.
type unfinished struct {
	*fakelauncher.Launcher
	none bool
}

func (l unfinished) Start(ctx context.Context, project, agent string, c spec.Command) (spec.Handle, error) {
	broke := errors.New("its label was not set")
	if l.none {
		return spec.Handle{}, broke
	}
	h, err := l.Launcher.Start(ctx, project, agent, c)
	return h, errors.Join(err, broke)
}

// A start whose launcher failed once the session ran is recorded as every
// launch is: its session's id kept, its line naming what failed, its place in
// the machine's room held, and the failure still the start's result. One that
// failed before there was a session records the failure alone.
//
// What it costs when this fails: an agent runs that nothing says was started,
// and a later round starts it a second time in the same worktree.
func TestAStartThatFailedOnceItsSessionRanIsRecorded(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		none bool
		did  string
		want []string
	}{
		"its session runs": {false, spec.LedgerStarted, []string{"kept", spec.LedgerStarted, spec.LedgerFailed}},
		"no session":       {true, "", []string{spec.LedgerFailed}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			x := &applied{l: fakelauncher.New()}
			d := x.deps()
			d.Launcher = unfinished{x.l, c.none}
			var did []string
			d.Launched = func(context.Context, Agent, string) error { did = append(did, "kept"); return nil }
			d.Log = func(_ context.Context, l spec.LedgerLine) error {
				did = append(did, l.Action)
				if !strings.Contains(l.Reason, "its label was not set") {
					t.Errorf("the %s line says %q, want what failed", l.Action, l.Reason)
				}
				return nil
			}
			var places []bool
			d.Room = func(context.Context, Agent, Action) (func(bool), error) {
				return func(launched bool) { places = append(places, launched) }, nil
			}
			res := Apply(t.Context(), Plan{Project: "acme", Actions: []Action{{Do: Start, Agent: "hub", Reason: "declared, not running"}}},
				[]Agent{agent("hub", "lead", "", "", 0, 0)}, map[string]Observed{}, d)
			if len(res) != 1 || res[0].Did != c.did || !strings.Contains(res[0].Err, "its label was not set") {
				t.Errorf("the start's result is %+v, want %q and its failure", res, c.did)
			}
			if !slices.Equal(did, c.want) {
				t.Errorf("it wrote %v, want %v", did, c.want)
			}
			if !slices.Equal(places, []bool{!c.none}) {
				t.Errorf("its place in the machine's room was told %v, want once, %v", places, !c.none)
			}
		})
	}
}

// A line the ledger did not take is told with why, and the start it is of
// stands.
//
// What it costs when this fails: a launch is written nowhere and nobody is
// told.
func TestALineTheLedgerDidNotTakeIsTold(t *testing.T) {
	t.Parallel()
	x := &applied{l: fakelauncher.New()}
	d := x.deps()
	full := errors.New("the disk is full")
	d.Log = func(context.Context, spec.LedgerLine) error { return full }
	var lost []string
	d.Lost = func(l spec.LedgerLine, err error) {
		if !errors.Is(err, full) {
			t.Errorf("a line was lost to %v, want %v", err, full)
		}
		lost = append(lost, l.Action+" "+l.Agent)
	}
	res := Apply(t.Context(), Plan{Project: "acme", Actions: []Action{{Do: Start, Agent: "hub", Reason: "declared, not running"}}},
		[]Agent{agent("hub", "lead", "", "", 0, 0)}, map[string]Observed{}, d)
	if len(res) != 1 || res[0].Err != "" || res[0].Did != spec.LedgerStarted {
		t.Errorf("the start's result is %+v, want it started", res)
	}
	if !slices.Equal(lost, []string{spec.LedgerStarted + " hub"}) {
		t.Errorf("the lines told as lost are %q, want hub's start alone", lost)
	}
}
