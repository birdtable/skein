package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The README's quick start reads as a roster with a project and its
// repos, and steps that each start with a command, its comment left off,
// each with the lines the README shows it printing.
//
// What it costs when this fails: the CI run checks another roster or
// other commands than the README gives a new user, and passes while the
// README is wrong.
func TestTheREADMEsQuickStartReadsAsStepsAndARoster(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	roster, steps, err := quickStart(string(b))
	if err != nil {
		t.Fatal(err)
	}
	if project(roster) == "" || len(repos(roster)) == 0 {
		t.Errorf("the roster has no project or no repo:\n%s", roster)
	}
	var texts []string
	for _, s := range steps {
		texts = append(texts, s.text)
		if strings.Contains(s.text, "#") || s.args[0] == "" {
			t.Errorf("a step keeps its comment, or has no command: %q", s.text)
		}
	}
	for _, want := range []string{"check", "up"} {
		if !slices.Contains(texts, want) {
			t.Errorf("the steps %q hold no skein %s", texts, want)
		}
	}
}

// A step holds when each line the README shows begins a line it printed,
// its end trimmed; a line the binary no longer prints, or prints another
// way, is named.
//
// What it costs when this fails: the README's output drifts from the
// binary's and the run stays green.
func TestAShownLineMustBeginAPrintedOne(t *testing.T) {
	t.Parallel()
	readme := "x\n## Quick start\n```toml\nproject = \"acme\"\n[agents]\nhub = { kind = \"lead\", repo = \"acme/hq\" }\n```\n" +
		"```console\n$ skein check\nok  2 agents\n\n$ skein setup --apply   # the plugin\n```\n## Next\n"
	roster, steps, err := quickStart(readme)
	if err != nil || project(roster) != "acme" || !slices.Equal(repos(roster), []string{"acme/hq"}) || len(steps) != 2 {
		t.Fatalf("roster %q, steps %+v, %v", roster, steps, err)
	}
	if steps[1].text != "setup --apply" || len(steps[1].shown) != 0 {
		t.Errorf("the comment is part of the step: %+v", steps[1])
	}
	if m := unshown(steps[0], "skein  v0.4.0\nok  2 agents, 0 teams   \n"); len(m) != 0 {
		t.Errorf("a printed line the README trims is not found: %v", m)
	}
	if m := unshown(steps[0], "skein  v0.4.0\nok  3 agents\n"); !slices.Equal(m, []string{"ok  2 agents"}) {
		t.Errorf("a line the binary does not print: %v", m)
	}
	if _, _, err := quickStart("no section\n"); err == nil {
		t.Error("a README with no quick start read")
	}
}
