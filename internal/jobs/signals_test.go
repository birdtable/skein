package jobs

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
	kspec "github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// fakeBlock is a system's block: no is Check's answer.
type fakeBlock struct{ no error }

func (b fakeBlock) Check() error  { return b.no }
func (fakeBlock) Refuses() string { return "needs a thing" }
func (fakeBlock) Argv(report, program string, args []string) []string {
	return slices.Concat([]string{"step", report, program}, args)
}
func (fakeBlock) Enter(string, string, []string, []string) error { return errors.New("not asked here") }

// A run is held by the system's block unless its job opts out or the system
// has none, and then says why; a block that can't be set refuses the run and
// names the setting that lifts it.
//
// What it costs when this fails: on a Mac whose sandbox is broken a test's
// kill by a wrong number ends the Engine and every session, unannounced.
func TestAJobIsConfinedUnlessItOptsOutOrTheSystemHasNoBlock(t *testing.T) {
	t.Parallel()
	broken := fakeBlock{no: errors.New("the system sandbox is gone")}
	none := fakeBlock{no: fmt.Errorf("%w: the kernel is old", kspec.ErrNoBlockHere)}
	outside := machine.Job{SignalsOutside: true}
	for _, c := range []struct {
		name  string
		job   machine.Job
		block kspec.SignalBlock
		held  bool
		open  string
	}{
		{"the block", machine.Job{}, fakeBlock{}, true, ""},
		{"no block on the system", machine.Job{}, nil, false, "on macOS and Linux only"},
		{"no block on this host", machine.Job{}, none, false, "gives no block of signals: the kernel is old"},
		{"opted out", outside, fakeBlock{}, false, "[jobs.deploy] in machine.toml sets signals_outside = true"},
		{"opted out where the block is broken", outside, broken, false, "signals_outside"},
	} {
		s, err := SignalsOf("deploy", c.job, c.block)
		if err != nil || (s.block != nil) != c.held || (s.Open == "") != c.held || !strings.Contains(s.Open, c.open) {
			t.Errorf("%s: %+v, %v; want held %v and %q", c.name, s, err, c.held, c.open)
		}
	}
	s, err := SignalsOf("tests", machine.Job{}, broken)
	if s != nil || !errors.Is(err, ErrNotConfined) || !strings.Contains(err.Error(), "the system sandbox is gone") || !strings.Contains(err.Error(), "signals_outside = true under [jobs.tests]") {
		t.Errorf("a broken block: %+v, %v", s, err)
	}
}

// Hold runs a held command through the block's step, by its full path, and
// an open one as it is, saying so; a red run behind the block says what the
// block refuses; and a step that could not set the block is a refusal with
// its reason, whose command is not run again without one.
//
// What it costs when this fails: a run reads as confined that is not, or a
// test that needs a signal outside is red with no word of why.
func TestHoldRunsACommandBehindTheBlockOrSaysItIsOpen(t *testing.T) { //nolint:paralleltest // serial: Hold sets this process's TMPDIR
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	root := isolate.TempDir(t)
	for _, c := range []struct { //nolint:paralleltest // serial, as the test is
		name    string
		signals *Signals
		argv    []string
		code    int
		fails   string // what the step writes where it can't set the block
		ran     []string
		said    string
		refused bool
		want    int
	}{
		{name: "held and green", signals: &Signals{job: "tests", block: fakeBlock{}}, argv: []string{self, "a", "b"}, ran: []string{"step", "", self, "a", "b"}},
		{name: "held and red", signals: &Signals{job: "tests", block: fakeBlock{}}, argv: []string{self}, code: 1, want: 1, ran: []string{"step", "", self}, said: "so is a program that needs a thing"},
		{name: "the block fails as it is set", signals: &Signals{job: "tests", block: fakeBlock{}}, argv: []string{self}, code: 1, want: ending.Code(ending.Refused), fails: "the dry run was refused", ran: []string{"step", "", self}, refused: true},
		{name: "open", signals: &Signals{job: "tests", Open: "no block here"}, argv: []string{"any", "a"}, ran: []string{"any", "a"}, said: "this run is not confined, it can signal any process of yours: no block here"},
		{name: "a program that is not there", signals: &Signals{job: "tests", block: fakeBlock{}}, argv: []string{"no-such-program-skein"}, want: 127},
	} {
		t.Run(c.name, func(t *testing.T) {
			var ran []string
			runs := 0
			host := func(_ context.Context, _ io.Writer, argv []string, _ ...func(string) error) (int, error) {
				runs++
				ran = slices.Clone(argv)
				if len(ran) > 1 && ran[0] == "step" {
					if dir := filepath.Dir(ran[1]); dir != os.Getenv("TMPDIR") {
						t.Errorf("the step reports to %s, outside the run's own temp folder", ran[1])
					}
					if c.fails != "" {
						if err := os.WriteFile(ran[1], []byte(c.fails), 0o600); err != nil {
							t.Fatal(err)
						}
					}
					ran[1] = ""
				}
				return c.code, nil
			}
			var said strings.Builder
			code, err := Hold(t.Context(), host, Run{Job: "tests", Argv: c.argv, Root: root, Out: &said, Signals: c.signals})
			if code != c.want || !slices.Equal(ran, c.ran) || runs > 1 {
				t.Errorf("exit %d after %d runs of %q; want %d and %q", code, runs, ran, c.want, c.ran)
			}
			if c.refused != errors.Is(err, ErrNotConfined) || (c.fails != "" && !strings.Contains(err.Error(), c.fails)) || (err != nil) != (c.refused || c.want == 127) {
				t.Errorf("error %v; want a refusal: %v", err, c.refused)
			}
			if got := said.String(); (c.said == "") != (got == "") || !strings.Contains(got, c.said) {
				t.Errorf("said %q, want %q", got, c.said)
			}
		})
	}
}

// check, doctor and skein job name each job that opts out, and doctor warns
// where the block can't be set, before a job is refused by it or runs unheld.
//
// What it costs when this fails: a job that can end every session of the
// user's stands in machine.toml with nothing that shows it.
func TestAnOptedOutJobAndABrokenBlockAreNamed(t *testing.T) {
	t.Parallel()
	got := OutsideJobs(map[string]machine.Job{"tests": {}, "restart": {SignalsOutside: true}, "deploy": {SignalsOutside: true}})
	if len(got) != 2 || !strings.HasPrefix(got[0], "deploy: signals_outside = true") || !strings.HasPrefix(got[1], "restart: ") {
		t.Errorf("the opted-out jobs: %q", got)
	}
	if w := BlockWarning(fakeBlock{no: errors.New("the system sandbox is gone")}); !strings.Contains(w, "refuses every job") || !strings.Contains(w, "the system sandbox is gone") {
		t.Errorf("a broken block: %q", w)
	}
	none := fakeBlock{no: fmt.Errorf("%w: the kernel is old", kspec.ErrNoBlockHere)}
	if w := BlockWarning(none); !strings.Contains(w, "does not keep") || !strings.Contains(w, "the kernel is old") || strings.Contains(w, "refuses every job") || strings.Contains(w, "\n") {
		t.Errorf("no block on this host: %q", w)
	}
	if a, b := BlockWarning(nil), BlockWarning(fakeBlock{}); a != "" || b != "" {
		t.Errorf("no block %q, a good one %q; want no warning", a, b)
	}
	if OpenMark(Holder{}) != "" || OpenMark(Holder{Unconfined: "why"}) == "" {
		t.Error("the listing marks a holder whose signals are open, and only that one")
	}
}
