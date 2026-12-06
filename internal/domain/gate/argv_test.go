package gate

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// argvRules are G-599's deny rules for a commit that skips its hooks,
// written as flag words: each pattern word meets one argv word, so a flag
// is matched where git reads one, and a message that only quotes it is one
// word that is not the flag.
func argvRules() []string {
	return []string{
		"Bash(git commit * --no-verify *)", // and --no-verify=1, and a prefix git takes for it
		"Bash(git commit * -n *)",          // and -n in a cluster of short flags, as git reads one
		"Bash(task push * --no-verify *)",  // a program whose parser the gate does not know
	}
}

// A deny pattern matches flags on the parsed argv, never on the text of a
// commit message (G-599): a message, or a heredoc, that quotes --no-verify
// or -n is let through, and a real -n, --no-verify, --no-verify=1, or -n in
// a cluster of short flags (-nm, -an, -anm) is denied, as a shell would hand
// git its words and git would read them. A cluster's value is not its
// flags (-uno, -mn), and a letter git commit does not know holds the word
// closed (-xn). In git a flag is read only before --, never in a value
// (--message's), --flag=value is the flag, and so is a prefix of it, which
// git's option parser takes for it (#1811). What the gate gives each
// line is testdata/argv.golden (SKEIN_GOLDEN=write writes it).
//
// What it costs when this fails: a commit whose message only names the
// flag is refused, as the whole-string glob refused it, or a real
// --no-verify slips past the hooks.
func TestFlagsOnArgv(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, line string
		denied     bool
	}{
		{"the flag in the message", `git commit -m "docs: say never --no-verify"`, false},
		{"-n in the message", `git commit -m "fix: the -n flag skips the hooks"`, false},
		{"in a heredoc", "git commit -F - <<'EOF'\ndocs: never --no-verify, never -n\nEOF", false},
		{"a real -n", `git commit -n -m "fix: the cap"`, true},
		{"a real --no-verify", `git commit --no-verify -m "fix: the cap"`, true},
		{"combined, -nm", `git commit -nm "fix: the cap"`, true},
		{"as --no-verify=1", `git commit --no-verify=1 -m "fix: the cap"`, true},
		{"combined, -an", `git commit -an -m "fix: the cap"`, true},
		{"combined, -anm", `git commit -anm "fix: the cap"`, true},
		{"-u's value, -uno", `git commit -uno -m "fix: the cap"`, false},
		{"-m's value, -mn", `git commit -mn`, false},
		{"an unknown letter, -xn", `git commit -xn -m "fix: the cap"`, true},
		{"a message opening with -", `git commit -am "-n is gone from the docs"`, false},
		// After --, -n is a path to git, not a flag. Another program may hand
		// what follows -- to a child that reads it as a flag: held, closed (R9).
		{"a path after --", `git commit -m "fix: the cap" -- -n`, false},
		{"not git, after --, held", `task push -- --no-verify`, true},
		{"-m's value is --", `git commit -m -- -n`, true},
		{"--message's value", `git commit --message --no-verify`, false},
		{"--message=, then -n", `git commit --message=x -n`, true},
		{"a prefix git takes", `git commit --no-verif -m "fix: the cap"`, true},
		{"a prefix, with =", `git commit --no-ver=1 -m "fix: the cap"`, true},
		// An abbreviated value-taking option is not read as taking its
		// value, so the word after it is held, closed (R9).
		{"--mess's value, held", `git commit --mess --no-verify`, true},
	}
	patterns := Patterns(argvRules(), nil)
	var b strings.Builder
	fmt.Fprintf(&b, "# %v\n", patterns)
	for _, c := range cases {
		rule, _, err := Gated(patterns, c.line)
		if err != nil {
			t.Errorf("%s: the line was not read: %v", c.name, err)
		}
		if got := rule != ""; got != c.denied {
			t.Errorf("%s: %q denied = %v (by %q), want %v", c.name, c.line, got, rule, c.denied)
		}
		verdict := "allowed"
		if rule != "" {
			verdict = "denied by " + rule
		}
		fmt.Fprintf(&b, "%-26s %-58s %s\n", c.name, strconv.Quote(c.line), verdict)
	}
	golden := filepath.Join("testdata", "argv.golden")
	if os.Getenv("SKEIN_GOLDEN") == "write" {
		if err := os.WriteFile(golden, []byte(b.String()), 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if b.String() != string(want) {
		t.Errorf("the gate gives:\n%s\nthe golden says:\n%s", b.String(), want)
	}
}
