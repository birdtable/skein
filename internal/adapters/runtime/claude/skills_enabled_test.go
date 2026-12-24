package claude

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// skills_enabled is an allow-list: each named skill is written "on" and
// every other skill the home holds "off" in skillOverrides; unset writes
// nothing, an empty list turns every one off, and a home whose skills can't
// be read writes nothing and says why (#136, R5).
//
// What it costs when this fails: every session lists every skill of the
// home and pays its context, or a half-read folder turns off a skill nobody
// named.
func TestSkillsEnabled(t *testing.T) {
	t.Parallel()
	home := isolate.TempDir(t)
	put(t, filepath.Join(home, "skills", "review", "SKILL.md"), "---\nname: review\ndescription: Review a diff\n---\nbody\n")
	put(t, filepath.Join(home, "skills", "slides", "SKILL.md"), "---\nname: \"deck\"\ndescription: Make slides\n---\n")
	put(t, filepath.Join(home, "skills", "notes.txt"), "not a skill")
	overrides := func(s spec.SettingsSpec) (map[string]string, bool, error) {
		t.Helper()
		b, err := SettingsFile(s)
		var out struct {
			Skills map[string]string `json:"skillOverrides"`
		}
		if jerr := json.Unmarshal(b, &out); jerr != nil {
			t.Fatalf("%v: %s", jerr, b)
		}
		return out.Skills, strings.Contains(string(b), keySkillOverrides), err
	}
	got, _, err := overrides(spec.SettingsSpec{SkillsEnabled: []string{"review"}, Home: home})
	if want := map[string]string{"review": "on", "deck": "off"}; err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("an allow-list of one: %v %v, want %v", got, err, want)
	}
	if got, _, err := overrides(spec.SettingsSpec{SkillsEnabled: []string{}, Home: home}); err != nil || got["review"] != "off" || got["deck"] != "off" {
		t.Errorf("an empty list turns every one off: %v %v", got, err)
	}
	if _, written, err := overrides(spec.SettingsSpec{Home: home}); err != nil || written {
		t.Errorf("unset writes no skillOverrides: %v %v", written, err)
	}
	if got, _, err := overrides(spec.SettingsSpec{SkillsEnabled: []string{"review"}, Home: isolate.TempDir(t)}); err != nil || !reflect.DeepEqual(got, map[string]string{"review": "on"}) {
		t.Errorf("a home with no skills folder: %v %v", got, err)
	}
	big := isolate.TempDir(t)
	put(t, filepath.Join(big, "skills", "huge", "SKILL.md"), strings.Repeat("x", MaxSkillFile+1))
	for name, s := range map[string]spec.SettingsSpec{
		"a SKILL.md past its cap": {SkillsEnabled: []string{"review"}, Home: big},
		"no config home":          {SkillsEnabled: []string{"review"}},
	} {
		if _, written, err := overrides(s); written || !errors.Is(err, spec.ErrUnread) || !strings.Contains(err.Error(), "skills_enabled") {
			t.Errorf("%s: written %v, err %v; want no skillOverrides and an unread error naming skills_enabled", name, written, err)
		}
	}
}

// A start's context is read part by part: the plugins Claude knows, each
// marked off where plugins_enabled leaves it out, and unread in size; the
// home's skills by what Claude lists of them, an off one not counted; and
// the tool definitions and system prompt, which are Claude's own, unread
// and never 0 (#136, R5).
//
// What it costs when this fails: the start context is said smaller than it
// is, an unread part is read as nothing, or the roster is told to cut what
// it already cut.
func TestAStartsContextIsReadByPart(t *testing.T) {
	t.Parallel()
	home := isolate.TempDir(t)
	put(t, filepath.Join(home, "settings.json"), `{"enabledPlugins": {"skein@acme": true, "charts@market": true}}`)
	put(t, filepath.Join(home, "skills", "review", "SKILL.md"), "---\nname: review\ndescription: Review a diff\n---\n")
	put(t, filepath.Join(home, "skills", "deck", "SKILL.md"), "---\nname: deck\ndescription: Make slides\n---\n")
	parts := startContext{}.StartContext(spec.SettingsSpec{Home: home, PluginsEnabled: []string{"skein@acme"}, SkillsEnabled: []string{"review"}})
	byName := map[string]spec.ContextPart{}
	for _, p := range parts {
		byName[p.Name] = p
	}
	if p := byName[PartPlugins]; p.Read || p.Cut != "plugins_enabled" || !slices.Equal(p.Items, []string{"charts@market (off)", "skein@acme"}) {
		t.Errorf("plugins: %+v", p)
	}
	if p := byName[PartHomeSkills]; !p.Read || p.Bytes != int64(len("review")+len("Review a diff")) || !slices.Equal(p.Items, []string{"deck (off)", "review"}) {
		t.Errorf("the home's skills: %+v", p)
	}
	for _, name := range []string{PartTools, PartPrompt} {
		if p := byName[name]; p.Read || p.Bytes != 0 || p.Why == "" {
			t.Errorf("%s: %+v, want unread with why", name, p)
		}
	}
	shutOff(t, filepath.Join(home, "skills"))
	if p := (startContext{}).StartContext(spec.SettingsSpec{Home: home})[1]; p.Read || p.Why == "" {
		t.Errorf("a skills folder that can't be read: %+v, want unread", p)
	}
}

// SkillFront reads the name and description of a SKILL.md's front matter,
// and nothing from a file without one, whatever the bytes.
func FuzzSkillFront(f *testing.F) {
	f.Add([]byte("---\nname: review\ndescription: \"Review a diff\"\n---\nbody"))
	f.Add([]byte("no front matter"))
	f.Add([]byte("---\nname:\n"))
	f.Fuzz(func(t *testing.T, b []byte) {
		name, desc := SkillFront(b)
		if !strings.HasPrefix(strings.TrimSpace(strings.SplitN(string(b), "\n", 2)[0]), "---") && (name != "" || desc != "") {
			t.Errorf("no front matter gave %q, %q", name, desc)
		}
	})
}

// A home whose skills folder is a file, or that is itself one, has its skills
// unread, on every system; a home with none has none.
//
// What it costs when this fails: on Windows a home that can't be read is taken
// for one with no skill, and no skill in it is written off (R5).
func TestAFileWhereTheSkillsFolderGoesIsUnread(t *testing.T) {
	t.Parallel()
	home := isolate.TempDir(t)
	if got, err := HomeSkills(home); err != nil || got != nil {
		t.Errorf("no skills folder: %v %v", got, err)
	}
	file := filepath.Join(home, "skills")
	put(t, file, "not a folder")
	for _, at := range []string{home, file} {
		if got, err := HomeSkills(at); err == nil || got != nil {
			t.Errorf("%s: %v %v, want its skills unread", at, got, err)
		}
	}
}
