package jobs

import (
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/machine"
)

// One matcher for Bash(...) rules, the heavy-job hook's and
// the stand-down hook's, each matched against one simple command anchored
// at its program. A leading * reaches into the program word (a path, a
// prefix of its name) and no further, so a command named only inside a
// quoted argument or an earlier command is not held, and ?, [ and { are
// literal as Claude reads them.
//
// What it costs when this fails: either `skein send x "task full"` waits
// behind the heavy slot, or a heavy run goes out bare beside one.
func TestARuleIsAnchoredAtTheProgramOfEachCommand(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		rule, cmd string
		want      bool
	}{
		{"*go test*-race*", "go test -race ./...", true},
		{"*go test*-race*", "/usr/local/go/bin/go test -race ./x", true},
		{"*go test*-race*", "echo go test -race", false},
		{"*task* pre-push*", "task pre-push", true},
		{"*task* pre-push*", "go-task pre-push", true},
		{"*task* pre-push*", "npx task pre-push", false},
		{"npm test *", "npm test", true},
		{"npm test *", "npm testing", false},
		{"killall:*", "killall node", true},
		{"killall:*", "killallx", false},
		{"pkill -f*", "pkill -f go test ./x", true},
		{"make test?", "make test?", true},
		{"make test?", "make tests", false},
		{"ls [a]", "ls [a]", true},
		{"ls [a]", "ls a", false},
		{"echo {a,b}", "echo {a,b}", true},
		{"echo {a,b}", "echo a", false},
		{"*", "anything at all", true},
		{"", "", false},
	} {
		if got := Pattern(c.rule, strings.Fields(c.cmd)); got != c.want {
			t.Errorf("%q on %q: %v, want %v", c.rule, c.cmd, got, c.want)
		}
	}
	if Pattern("go test *", nil) || Rule("Read(*)", []string{"x"}) || !Rule("Bash(go test *)", []string{"go", "test"}) {
		t.Error("rule forms")
	}
	// a wrapper or an assignment the reader takes off leaves the program first
	for _, cmd := range []string{"env GOFLAGS=x go test -race ./...", "FOO=1 go test -race ./...", "timeout 600 go test -race ./...", "cd x && go test -race ./... | tail"} {
		if got, _ := Match(map[string]machine.Job{"heavy-test": {Commands: []string{"Bash(*go test*-race*)"}}}, cmd); got != "heavy-test" {
			t.Errorf("%q: %q", cmd, got)
		}
	}
}

// After quoted text became data, the hook still held commands whose heavy words were
// only text: a heredoc's body, a --body, a skein send note, a node -e
// script, or a line already run under skein job; the --body "$(cat <<'EOF'
// ...)" form was read by the old hand parser as unparsed whenever the body
// held an apostrophe, and held as one string. The hook reads the shell
// line and matches a rule only in command position, so those
// pass, and a heavy command run bare is still held.
//
// What it costs when this fails: each hold is a wasted call and a rewrite,
// and agents learn to encode their text to get past the hook.
func TestTheHookHoldsOnlyCommandsAndNeverText(t *testing.T) {
	t.Parallel()
	jobs := map[string]machine.Job{
		"heavy-test": {Slots: 1, Commands: []string{"Bash(*go test*)", "Bash(npx vitest run*)", "Bash(make race*)", "Bash(*testing*)"}},
	}
	held := func(cmd string) bool {
		in := ToolUse{ToolName: "Bash"}
		in.ToolInput.Command = cmd
		_, ok := Decide(jobs, in, "skein", nil)
		return ok
	}
	for _, cmd := range []string{
		"cat > internal/x/zz_budget_race_test.go <<'EOF'\npackage x\n\nimport \"testing\"\n\n// go test -race ./...\nfunc TestX(t *testing.T) {}\nEOF",
		"python3 - <<'E'\ns = open('a.go').read()\ns = s.replace('go test ./...', 'npx vitest run')\nopen('a.go', 'w').write(s)\nE",
		"skein job heavy-test -- sh -c 'git checkout x && go test ./...'",
		`gh pr comment 7 --body "ran go test ./... and npx vitest run, both green"`,
		`skein send hub "go test ./... is green at 3f2a9c1" --apply`,
		`node -e "console.log('go test ./...')"`,
		// the hand parser lost its place on the apostrophe in a heredoc
		// inside $( ) and matched the whole line as one string
		"gh pr create --title x --body \"$(cat <<'EOF'\nIt doesn't run go test ./... yet.\nEOF\n)\"",
		"gh issue comment 7 --body \"$(cat <<'EOF'\ngo test -race ./... passed; it's done\nEOF\n)\"",
		// a draft written to a file, its delimiter quoted: its backticks are text
		"cat > $S/review.md <<'EOF'\nRun `go test ./...` before it lands.\nEOF",
		`echo "go test"`,
		`gh issue comment 7 --body '... go test ./... ...'`,
	} {
		if held(cmd) {
			t.Errorf("%q was held", cmd)
		}
	}
	for _, cmd := range []string{
		"go test ./...", "cd x && npx vitest run", "make race", "FOO=1 go test -race ./... | tail -5",
		// with its delimiter unquoted, the shell runs what a heredoc holds in backticks
		"cat > review.md <<EOF\nRun `go test ./...` before it lands.\nEOF",
		// a line that can't be read is matched as one string, its text too
		"cat > review.md <<'EOF'\ngo test ./...\n",
	} {
		if !held(cmd) {
			t.Errorf("%q went through bare", cmd)
		}
	}
}

// A make goal whose recipe takes the heavy-test
// slot itself, through $(HEAVY), is never told to wrap, and is refused when
// wrapped: the recipe's own job would queue behind the wrapper's slot until
// a person stopped it. Bare, it goes through; verify, which runs them, too.
//
// What it costs when this fails: the hook refuses the bare goal, the agent
// wraps it as told, and the slot holds nothing but a wait.
func TestAGoalThatTakesTheHeavySlotItselfIsNeverWrapped(t *testing.T) {
	t.Parallel()
	jobs := map[string]machine.Job{
		"heavy-test": {Slots: 1, Commands: []string{"Bash(make e2e*)", "Bash(make smoke*)", "Bash(make parity*)", "Bash(make verify*)", "Bash(*make --no-print-directory*)"}},
	}
	decide := func(cmd string) (string, bool) {
		in := ToolUse{ToolName: "Bash"}
		in.ToolInput.Command = cmd
		b, ok := Decide(jobs, in, "skein", nil)
		return string(b), ok
	}
	for _, goal := range append(slices.Clone(HeavyTaking()), "verify") {
		bare := "make --no-print-directory " + goal
		if why, held := decide(bare); held {
			t.Errorf("%q was held: %s", bare, why)
		}
		wrapped := "skein job heavy-test -- sh -c 'cd x && " + bare + "'"
		if why, held := decide(wrapped); !held || !strings.Contains(why, "takes the machine's slot itself") {
			t.Errorf("%q was not refused as its own slot's: %q", wrapped, why)
		}
	}
	if _, held := decide("make e2e-webkit-run"); !held {
		t.Error("a make goal not in HeavyTaking() went through bare")
	}
}
