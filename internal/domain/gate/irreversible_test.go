package gate

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The lines every case of TestIrreversibleEmpty puts to the gate.
var irreversibleLines = []string{
	"git push origin main",
	"cd web && git push --force origin HEAD",
	"git status",
	"rm -rf build",
	"echo 'git push origin main'",
}

// No tag is built in, so a roster that
// tags nothing gates nothing; one tag gates that line and no other; and a
// roster that can't be read holds every push, closed, because the list it
// would have given may name it. What the gate holds for each case and line
// is testdata/irreversible.golden (SKEIN_GOLDEN=write writes it).
//
// What it costs when this fails: the engine gates a line no roster tagged,
// a person's own tag does not hold its line, or an unreadable roster lets
// every push through.
func TestIrreversibleEmpty(t *testing.T) {
	cases := []struct {
		name   string
		rules  []string
		unread error
	}{
		{"no tags", nil, nil},
		{"one tag, Bash(git push *)", []string{"Bash(git push *)"}, nil},
		{"the roster unread", []string{"Bash(rm *)"}, errors.New("skein.toml: unreadable")},
	}
	var b strings.Builder
	for _, c := range cases {
		fmt.Fprintf(&b, "# %s: %v\n", c.name, Patterns(c.rules, c.unread))
		for _, l := range irreversibleLines {
			rule, _, err := Gated(Patterns(c.rules, c.unread), l)
			held := "passes"
			if rule != "" {
				held = "held by " + rule
			}
			if err != nil {
				held += " (unparsed)"
			}
			fmt.Fprintf(&b, "%-42s %s\n", l, held)
		}
	}
	golden := filepath.Join("testdata", "irreversible.golden")
	if os.Getenv("SKEIN_GOLDEN") == "write" {
		if err := os.WriteFile(golden, []byte(b.String()), 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(golden) //nolint:gosec // the package's own golden
	if err != nil {
		t.Fatal(err)
	}
	if b.String() != string(want) {
		t.Errorf("the gate holds:\n%s\nthe golden says:\n%s", b.String(), want)
	}
}

// A [rules] line on a name 0.6 retires gates the command under today's name.
//
// What it costs when this fails: a command a person has to allow each time
// runs without asking from the day it is renamed.
func TestARuleOnARetiredCommandGatesItsNewName(t *testing.T) {
	t.Parallel()
	for _, rule := range []string{"Bash(skein stop *)", "Bash(skein *stop* *)", "Bash(* skein stop *)"} {
		gatesStop(t, Patterns([]string{rule}, nil))
	}
}

// gatesStop holds pats to gating a stop under every name and no start.
func gatesStop(t *testing.T, pats []string) {
	t.Helper()
	for line, gated := range map[string]bool{"skein agent stop web": true, "skein fleet stop --apply": true, "skein stop web": true, "skein agent start web": false} {
		if rule, _, err := Gated(pats, line); err != nil || (rule != "") != gated {
			t.Errorf("%q by %q: rule %q, %v, want gated %v", line, pats, rule, err, gated)
		}
	}
}

// A rule on skein status holds the list skein agent gives, with any flags,
// and no command behind them.
//
// What it costs when this fails: an agent denied skein status reads it with
// --fleet, or can send no message once it asks for --json.
func TestARuleOnStatusHoldsTheListWithAnyFlagAndNoVerb(t *testing.T) {
	t.Parallel()
	rules := []string{"Bash(skein status *)"}
	for line, held := range map[string]bool{
		"skein agent": true, "skein agent --fleet acme --json": true, "skein agent -q": true, "skein agent --plain list": true,
		"skein agent --json send web hi": false, "skein agent --fleet acme send web hi": false, "skein fleet --json": false,
	} {
		rule, _, err := Gated(Patterns(rules, nil), line)
		if err != nil || (rule != "") != held {
			t.Errorf("%s is held by %q, %v", line, rule, err)
		}
	}
}
