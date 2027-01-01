package runcost

import (
	"errors"
	"testing"
	"time"
)

var sink []byte //nolint:gochecknoglobals // a test's allocation, kept from the compiler

// What was spent between two readings is their difference: the CPU time
// the reader gave, and at least what was allocated between them. A CPU time
// unread at either end is unread, never 0.
//
// What it costs when this fails: a round's cost is the process's whole life,
// or a CPU time not read reads as none spent.
func TestWhatWasSpentBetweenTwoReadingsIsTheirDifference(t *testing.T) {
	t.Parallel()
	cpu := 3 * time.Second
	reader := func() (time.Duration, error) { return cpu, nil }
	was := Read(reader)
	sink = make([]byte, 1<<20)
	cpu += 40 * time.Millisecond
	got := Read(reader).Since(was)
	if got.CPUErr != nil || got.CPU != 40*time.Millisecond {
		t.Errorf("cpu %v (%v), want 40ms read", got.CPU, got.CPUErr)
	}
	if got.AllocBytes < 1<<20 || got.GCCPU < 0 || got.CgoCalls < 0 {
		t.Errorf("allocated %d, collector %v, cgo calls %d", got.AllocBytes, got.GCCPU, got.CgoCalls)
	}
	if got := Read(nil).Since(was); !errors.Is(got.CPUErr, ErrNoCPU) || got.CPU != 0 {
		t.Errorf("no reader: cpu %v (%v), want unread", got.CPU, got.CPUErr)
	}
	failed := errors.New("refused")
	if got := Read(reader).Since(Read(func() (time.Duration, error) { return 0, failed })); !errors.Is(got.CPUErr, failed) || got.CPU != 0 {
		t.Errorf("a failed start: cpu %v (%v), want unread", got.CPU, got.CPUErr)
	}
}

// Name is the program's own name and its first word that is not a flag:
// what a round's starts are counted by, never a path or a value.
//
// What it costs when this fails: a round's starts are keyed by a person's
// paths, or one key a command line, so the counts never add up.
func TestAStartIsNamedByItsProgramAndItsFirstWord(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		prog string
		args []string
		want string
	}{
		{"/box/bin/tmux", []string{"list-sessions", "-F", "x"}, "tmux list-sessions"},
		{"/box/bin/acme", []string{"print", "gui/501/x"}, "acme print"},
		{"claude", []string{"--json", "agents"}, "claude agents"},
		{"/box/bin/nvidia-smi", nil, "nvidia-smi"},
		{"/box/Skein Engine", []string{"fleets"}, "skein-engine fleets"},
	} {
		if got := Name(c.prog, c.args...); got != c.want {
			t.Errorf("Name(%q, %q) = %q, want %q", c.prog, c.args, got, c.want)
		}
	}
}
