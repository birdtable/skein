package roster

import (
	"slices"
	"strings"
	"testing"
)

// A [skills] dispatch entry that names a file the team repo holds is
// accepted; one whose file is missing, whose path is absolute, or whose
// path climbs with .. is refused at its line, naming the key; and a key
// that is no skill is refused too.
//
// What it costs when this fails: sessions start on skein's dispatch text
// while the roster says the team's, or a roster reads a file outside its
// own repo into every lead's skill.
func TestSkillsKey(t *testing.T) {
	t.Parallel()
	repo := []string{"skills/dispatch.md", "dispatch.md"}
	exists := func(rel string) bool { return slices.Contains(repo, rel) }
	at := func(key, p string) SkillPath { return SkillPath{Key: key, Path: p, File: "skein.toml", Line: 7} }

	for _, ok := range []string{"skills/dispatch.md", "./skills/dispatch.md", "dispatch.md"} {
		if got := SkillsFindings([]SkillPath{at(SkillDispatch, ok)}, exists); len(got) != 0 {
			t.Errorf("%q, a file in the team repo: %v, want accepted", ok, got)
		}
	}
	for p, want := range map[string]string{
		"skills/missing.md":                     "is no file in the team repo",
		"../other/skills/dispatch.md":           "has a ..",
		"skills/../../dispatch.md":              "has a ..",
		"/home/someone/acme/skills/dispatch.md": "is absolute",
		`C:\acme\dispatch.md`:                   "is absolute",
		"":                                      "names no file",
	} {
		got := SkillsFindings([]SkillPath{at(SkillDispatch, p)}, exists)
		if len(got) != 1 || !strings.Contains(got[0].Text, want) || !strings.HasPrefix(got[0].String(), "skein.toml:7: skills.dispatch: ") {
			t.Errorf("%q: %v, want one finding at skein.toml:7 for skills.dispatch, saying %q", p, got, want)
		}
	}
	if got := SkillsFindings([]SkillPath{at("standdown", "skills/dispatch.md")}, exists); len(got) != 1 || !strings.Contains(got[0].Text, "not a skill") {
		t.Errorf("a key that is no skill: %v, want refused", got)
	}
}
