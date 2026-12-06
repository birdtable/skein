package repo

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
)

// learnerName is a steward or learner in a file's or a folder's name.
var learnerName = regexp.MustCompile(`(?i)steward|learner`)

// learnerSkill is a skill by those names, as a plugin writes its path (skills/<name>/SKILL.md).
var learnerSkill = regexp.MustCompile(`(?i)skills/[^/"'\s]*(?:steward|learner)`)

// selfRoster is a prompt telling an agent to change its own roster: to propose, edit or rewrite
// its own roster, kind, agent file or instructions.
var selfRoster = regexp.MustCompile(`(?i)\b(?:propose|suggest|make|write|edit|rewrite|amend|update|change)\b[^.\n]{0,40}\b(?:its|your|their) own (?:roster|kind|agent file|instructions)`)

// learnerExempt is where the tree may name one: a fixture (testdata), the
// register that record why skein does not learn, and this test's own plants.
func learnerExempt(p string) bool {
	return slices.Contains(strings.Split(p, "/"), "testdata") ||
		strings.HasPrefix(p, "docs/register/") || p == "internal/tooling/repo/learner_test.go"
}

// learnerFaults names each file of files that ships a learner: one named for a steward or a
// learner (its own name or a folder's), a skill by those names, or a prompt telling an agent to
// change its own roster. exempt says which paths may.
func learnerFaults(files map[string][]byte, exempt func(string) bool) []string {
	var faults []string
	names := make([]string, 0, len(files))
	for p := range files {
		names = append(names, p)
	}
	sort.Strings(names)
	for _, p := range names {
		if exempt(p) {
			continue
		}
		if learnerName.MatchString(p) {
			faults = append(faults, fmt.Sprintf("%s: a steward or learner by its name (ruling 73: skein does not learn)", p))
			continue
		}
		if strings.HasSuffix(path.Base(p), ".svg") || strings.HasSuffix(p, ".png") {
			continue
		}
		text := string(files[p])
		if m := learnerSkill.FindString(text); m != "" {
			faults = append(faults, fmt.Sprintf("%s:%d: a skill by a learner's name, %s (ruling 73)", p, lineAt(text, m), m))
		}
		if m := selfRoster.FindString(text); m != "" {
			faults = append(faults, fmt.Sprintf("%s:%d: a prompt telling an agent to change its own roster, %q (ruling 73)", p, lineAt(text, m), m))
		}
	}
	return faults
}

func lineAt(text, m string) int { return strings.Count(text[:strings.Index(text, m)], "\n") + 1 }

// The engine ships no learner (ruling 73, #2624): no tracked file outside testdata, the
// decisions and the register is a steward's or a learner's agent file, a skill by those names,
// or a prompt telling an agent to propose changes to its own roster. A fixture may hold one.
//
// What it costs when this fails: skein ships an agent that rewrites the roster it runs under,
// and a project's fleet stops being the one its people wrote down.
func TestEngineShipsNoLearner(t *testing.T) {
	t.Parallel()
	files := map[string][]byte{}
	for p, f := range repoTree(t) {
		files[p] = f.Data
	}
	for _, f := range learnerFaults(files, learnerExempt) {
		t.Error(f)
	}

	// controls: each planted learner reds, naming its file; the same under testdata does not
	ask := "Propose " + "changes to your own roster when a lane is slow."
	for _, c := range []struct{ path, body, want string }{
		{"internal/learner.md", "# an agent\n", "internal/learner.md: a steward or learner by its name"},
		{"kinds/process-steward.toml", "model = \"opus\"\n", "kinds/process-steward.toml"},
		{"internal/hook/x.go", "var s = \"skills/" + "learner/SKILL.md\"\n", "internal/hook/x.go:1: a skill"},
		{"internal/hook/brief.md", "Read your brief.\n" + ask + "\n", "internal/hook/brief.md:2: a prompt"},
	} {
		fs := learnerFaults(map[string][]byte{c.path: []byte(c.body)}, learnerExempt)
		if len(fs) != 1 || !strings.Contains(fs[0], c.want) {
			t.Errorf("planted %s: want one fault with %q, got %q", c.path, c.want, fs)
		}
	}
	if fs := learnerFaults(map[string][]byte{"internal/x/testdata/steward/learner.md": []byte(ask)}, learnerExempt); len(fs) != 0 {
		t.Errorf("control, a fixture under testdata: %q", fs)
	}
	if fs := learnerFaults(map[string][]byte{"internal/hook/brief.md": []byte("A steward reads the roster; you propose changes to the plan.\n")}, learnerExempt); len(fs) != 0 {
		t.Errorf("control, words about a steward that ship none: %q", fs)
	}
}
