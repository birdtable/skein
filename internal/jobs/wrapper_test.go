package jobs_test

import (
	"testing"

	"github.com/birdtable/skein/internal/jobs"
	"github.com/birdtable/skein/internal/machine"
)

// A fleet's own slot wrapper takes the slot itself, with its own priority,
// so a command it leads needs no skein job around it (#3483): a rule is
// anchored at the program, and never reaches the tier the wrapper carries.
//
// What it costs when this fails: the hook refuses the wrapper, and its
// caller queues behind every builder, or is told to run sh -c.
func TestASlotWrapperThatLeadsACommandNeedsNoSkeinJob(t *testing.T) {
	t.Parallel()
	heavy := map[string]machine.Job{"heavy-test": {Slots: 1, Commands: []string{
		"Bash(*task* pre-push*)", "Bash(*task* release*)", "Bash(*go test*-race*)",
	}}}
	const wrapper = "node /f/platform/bin/slot.mjs --first "
	for _, tier := range []string{
		"go tool -modfile=tools/task.mod task pre-push",
		"go tool -modfile=tools/task.mod task release",
		"go test -race ./...",
	} {
		if name, ok := jobs.Match(heavy, wrapper+tier); ok {
			t.Errorf("%q needs %s, and the wrapper takes the slot itself", wrapper+tier, name)
		}
	}
	// The control: with no wrapper the rules do hold a run.
	if name, ok := jobs.Match(heavy, "go test -race ./..."); !ok || name != "heavy-test" {
		t.Errorf("go test -race, bare: %q %v, want heavy-test", name, ok)
	}
}
