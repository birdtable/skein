package claude

// skills_enabled, the roster's allow-list of the skills a config home holds
// (#136): each skill in the home's skills folder is listed in every
// session's context. Claude's skillOverrides turns one off by its name
// ("off"), and a launch's settings file wins over the person's own for each
// name it gives, so the list is written as every skill the home holds: the
// named ones "on", every other one "off". Plugin skills are not covered by
// skillOverrides; plugins_enabled cuts those. Read 2026-12-09 at
// code.claude.com/docs/en/skills.

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"

	"github.com/birdtable/go-files/nowait"

	"github.com/birdtable/skein/internal/kernel/folder"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// keySkillOverrides is Claude's settings key for a skill's visibility.
const keySkillOverrides = "skillOverrides"

// MaxSkillFile is the most read of one SKILL.md, and MaxSkills the most
// skills one home's folder is read for.
const (
	MaxSkillFile = 256 << 10
	MaxSkills    = 1000
)

// A HomeSkill is one skill of a config home: its folder's name, and the name
// and description its SKILL.md's front matter gives, which is what Claude
// lists of it.
type HomeSkill struct {
	Dir, Name, Description string
}

// HomeSkills are the skills in home's skills folder, by folder name, each
// a folder holding SKILL.md. A home with no skills folder holds none. A
// folder or a SKILL.md that can't be read is an error, and there is no list:
// a skill skein can't read is never written off, nor a list half read (R5).
func HomeSkills(home string) ([]HomeSkill, error) {
	if home == "" {
		return nil, errors.New("its config home is unread")
	}
	dir := filepath.Join(home, "skills")
	ents, err := folder.Entries(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if len(ents) > MaxSkills {
		return nil, fmt.Errorf("%s holds more than %d entries", dir, MaxSkills)
	}
	var out []HomeSkill
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		path := filepath.Join(dir, e.Name(), "SKILL.md")
		b, err := readNoWait(path, MaxSkillFile)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			continue
		case errors.Is(err, nowait.ErrOverCap):
			return nil, fmt.Errorf("%s is more than %d bytes", path, MaxSkillFile)
		case err != nil:
			return nil, err
		}
		name, desc := SkillFront(b)
		if name == "" {
			name = e.Name()
		}
		out = append(out, HomeSkill{Dir: e.Name(), Name: name, Description: desc})
	}
	return out, nil
}

// SkillFront is the name and description a SKILL.md's front matter gives:
// the lines between a first line "---" and the next, each "key: value",
// a value's quotes taken off. A file with no front matter gives neither.
func SkillFront(b []byte) (name, description string) {
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 0, 4096), MaxSkillFile)
	if !sc.Scan() || strings.TrimSpace(sc.Text()) != "---" {
		return "", ""
	}
	for sc.Scan() {
		line := sc.Text()
		if strings.TrimSpace(line) == "---" {
			break
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		switch strings.TrimSpace(k) {
		case "name":
			name = v
		case "description":
			description = v
		}
	}
	return name, description
}

// enableSkills adds s's skillOverrides to out, a settings file's keys: each
// skill skills_enabled names "on", every other one the home holds "off".
// Unset, it adds nothing. Where the home's skills can't be read it adds
// nothing and says why, wrapping spec.ErrUnread.
func enableSkills(out map[string]any, s SettingsSpec) error {
	if s.SkillsEnabled == nil {
		return nil
	}
	held, err := HomeSkills(s.Home)
	if err != nil {
		return fmt.Errorf("skills_enabled wrote no skillOverrides, so every skill the home holds is listed: its skills are %w: %w", spec.ErrUnread, err)
	}
	on := make(map[string]string, len(held)+len(s.SkillsEnabled))
	for _, sk := range held {
		on[sk.Name] = "off"
	}
	for _, name := range s.SkillsEnabled {
		on[name] = "on"
	}
	out[keySkillOverrides] = on
	return nil
}

// skillOn is whether the skill called name is listed under s's allow-list.
func skillOn(s SettingsSpec, name string) bool {
	return s.SkillsEnabled == nil || slices.Contains(s.SkillsEnabled, name)
}
