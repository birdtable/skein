package hook

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/config"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A deny rule's refusal names the rule, where it is written, the command of
// the line that matched and the why (#3590).
//
// What it costs when this fails: an agent is refused with no reason, and
// does not find the command it may run instead.
func TestADenyRuleRefusalSaysWhy(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv
	dir := filepath.Join(t.TempDir(), "acme")
	if err := os.CopyFS(dir, os.DirFS("testdata/acme")); err != nil {
		t.Fatal(err)
	}
	kind := filepath.Join(dir, "kinds", "builder.toml")
	b, err := os.ReadFile(kind)
	if err != nil {
		t.Fatal(err)
	}
	rules := "deny = [{ rule = \"Bash(gh pr comment*)\", why = \"comment with gh issue comment <PR number>\" }, \"Bash(npm publish:*)\", \"Bash(git commit -n*)\", \"Bash(git commit * -n *)\"]\n"
	if err := os.WriteFile(kind, append([]byte(rules), b...), 0o600); err != nil {
		t.Fatal(err)
	}
	var x0 *fixture
	said := func(cmd string) string {
		x := newFixture(t, "builder-2", "building")
		x.d.Load = func(string) (*Project, error) {
			tr, err := config.Load(config.Paths{Roster: filepath.Join(dir, "skein.toml"), Machine: "testdata/machine.toml"})
			if err != nil {
				return nil, err
			}
			return &Project{Tree: tr}, nil
		}
		x.run("PreToolUse", GuardGate, bash(cmd))
		x0 = x
		return denied(t, x)
	}
	// the decision carries its rule, which status counts (#3590)
	said("npm publish")
	if e := x0.events[len(x0.events)-1]; e.Kind != spec.SpoolGuardDecision || e.Str("rule") != "Bash(npm publish:*)" {
		t.Errorf("the recorded decision names no rule: %+v", e.Data)
	}
	for _, line := range []string{"gh pr comment 1", "gh pr comment 1 && gh pr merge 1"} {
		got := said(line)
		for _, want := range []string{"Bash(gh pr comment*)", "builder.toml:1 deny", `"gh pr comment 1"`, "gh issue comment"} {
			if !strings.Contains(got, want) {
				t.Errorf("%q: refusal %q does not say %q", line, got, want)
			}
		}
	}
	if got := said("gh issue comment 1"); got != "" {
		t.Errorf("gh issue comment was refused: %q", got)
	}
	if got := said("npm publish --tag next"); !strings.Contains(got, "Bash(npm publish:*)") || !strings.Contains(got, "gives no why") {
		t.Errorf("a rule written alone: %q", got)
	}
	// A flag is read as the command reads it, so the shapes a glob over the
	// whole line misses are refused too (#559).
	for _, line := range []string{"git commit -n", `git -C ../shop commit -nm "x"`, "git commit -a -nm x"} {
		if got := said(line); !strings.Contains(got, "Bash(git commit") {
			t.Errorf("%q passed a rule on -n: %q", line, got)
		}
	}
	if got := said(`git commit -m "the a -n b case"`); got != "" {
		t.Errorf("a message that quotes the flag was refused: %q", got)
	}
}
