package main

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/jobs"
)

// takesCheck is a held call whose TAKE names the check slot, as a quoted template or a word.
var takesCheck = regexp.MustCompile(`task: held, vars: \{[^\n]*TAKE: (?:'[^'\n]*check[^'\n]*'|[^,}'\n]*check)`)

// checkTakers is each task in text, a Taskfile, that takes the check slot itself, through
// held, sorted.
func checkTakers(text string) []string {
	_, body, _ := strings.Cut(text, "\ntasks:\n")
	names, chunks := taskHead.FindAllStringSubmatch(body, -1), taskHead.Split(body, -1)[1:]
	var got []string
	for i, chunk := range chunks {
		if takesCheck.MatchString(chunk) {
			got = append(got, names[i][1])
		}
	}
	slices.Sort(got)
	return got
}

// Test (#3450, carried from main's TestSelfTakingNamesEveryGoalThatTakesTheCheckSlot):
// the tasks that take the check slot themselves are jobs.TaskSelfTaking, no more and no
// fewer, and none of jobs.TaskSlotFree takes it. skein job reads that list to leave a run
// that takes its own slot unwrapped. The control plants one more task that takes it, which
// must make the lists differ.
//
// What it costs when this fails: skein job check wraps a run that takes the check slot
// itself and it waits forever behind its own hold, or a run that takes none goes past the
// machine's slot unwrapped.
func TestSelfTakingNamesEveryTaskThatTakesTheCheckSlot(t *testing.T) {
	t.Parallel()
	text := read(t, "Taskfile.yml")
	got, want := checkTakers(text), slices.Sorted(slices.Values(jobs.TaskSelfTaking()))
	if len(got) == 0 {
		t.Fatal("no task takes the check slot through held, so this checked nothing")
	}
	if !slices.Equal(got, want) {
		t.Errorf("the tasks that take the check slot themselves are %v, and jobs.TaskSelfTaking is %v", got, want)
	}
	for _, g := range jobs.TaskSlotFree() {
		if slices.Contains(got, g) {
			t.Errorf("%s is in jobs.TaskSlotFree and takes the check slot", g)
		}
	}
	planted := text + "\n  sneak:\n    cmds: [{task: held, vars: {RUN: tier-pre-push, TAKE: check}}]\n"
	if slices.Equal(checkTakers(planted), want) {
		t.Error("a planted task that takes the check slot was not seen, so the test cannot tell")
	}
}
