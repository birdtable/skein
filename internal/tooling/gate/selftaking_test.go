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

// ownBlock is the own of docs/testing.md's [jobs.check], its rules.
var ownBlock = regexp.MustCompile(`(?s)\[jobs\.check\]\n\s+own = \[\n(.*?)\n\s+\]`)

// ownRules is each rule ownBlock holds in text, docs/testing.md.
func ownRules(text string) []string {
	m := ownBlock.FindStringSubmatch(text)
	if m == nil {
		return nil
	}
	var rules []string
	for _, r := range regexp.MustCompile(`"([^"]+)"`).FindAllStringSubmatch(m[1], -1) {
		rules = append(rules, r[1])
	}
	return rules
}

// ownOff is what is wrong with rules as the own of a machine that runs text's
// tasks, a Taskfile: a way of typing a task that takes the check slot itself
// that no rule matches, and a task that does not take it that one does.
func ownOff(text string, rules []string) []string {
	takers := checkTakers(text)
	_, body, _ := strings.Cut(text, "\ntasks:\n")
	var off []string
	for _, m := range taskHead.FindAllStringSubmatch(body, -1) {
		takes := slices.Contains(takers, m[1])
		for _, how := range []string{"task ", "go tool -modfile=tools/task.mod task "} {
			for _, line := range []string{how + m[1], how + m[1] + " FULL=1"} {
				words := strings.Fields(line)
				if named := slices.ContainsFunc(rules, func(r string) bool { return jobs.Rule(r, words) }); named != takes {
					off = append(off, line)
				}
			}
		}
	}
	return off
}

// Test (carried from main's TestSelfTakingNamesEveryGoalThatTakesTheCheckSlot):
// the own that docs/testing.md gives a machine for this repo names every task that takes
// the check slot itself, each way it is typed, and no other. skein names none of them, so
// that block is what a person copies into machine.toml. The controls plant one more task
// that takes the slot, and drop a rule, each of which must be seen.
//
// What it costs when this fails: skein job check wraps a run that takes the check slot
// itself and it waits forever behind its own hold, or a run that takes none goes past the
// machine's slot unwrapped.
func TestTheDocsOwnNamesEveryTaskThatTakesTheCheckSlot(t *testing.T) {
	t.Parallel()
	text, rules := read(t, "Taskfile.yml"), ownRules(read(t, "docs/testing.md"))
	if len(checkTakers(text)) == 0 || len(rules) == 0 {
		t.Fatalf("%d tasks take the check slot through held and docs/testing.md's own has %d rules, so this checked nothing", len(checkTakers(text)), len(rules))
	}
	for _, line := range ownOff(text, rules) {
		t.Errorf("%q: docs/testing.md's own and the Taskfile differ on whether it takes the check slot itself", line)
	}
	planted := text + "\n  sneak:\n    cmds: [{task: held, vars: {RUN: tier-pre-push, TAKE: check}}]\n"
	if len(ownOff(planted, rules)) == 0 {
		t.Error("a planted task that takes the check slot was not seen, so the test cannot tell")
	}
	if len(ownOff(text, rules[1:])) == 0 {
		t.Error("a rule left out was not seen, so the test cannot tell")
	}
}
