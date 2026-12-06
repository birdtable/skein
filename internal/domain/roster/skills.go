package roster

// Whether a [skills] entry names a file the team repo holds. An entry
// replaces the text of a skill skein ships for the sessions it is set on,
// so check refuses one it could not read from the team repo rather than
// starting sessions on skein's text. Whether a file exists comes in as a
// value, read by the caller.

import (
	"fmt"
	"path"
	"slices"
	"strings"
)

// SkillDispatch is the dispatch skill's [skills] key, the first skill whose
// shipped text a team can replace; the others are added when their keys are.
const SkillDispatch = "dispatch"

// SkillKeys are the [skills] table's keys.
func SkillKeys() []string { return []string{SkillDispatch} }

// skillsRow is [skills] dispatch as the key table's proposed row: a path in
// the team repo, set in the project's file, and skein's shipped text where
// none is set.
func skillsRow() KeyRow {
	return KeyRow{Name: "skills." + SkillDispatch, Class: classOverride, Type: "string", Levels: levelProject, Default: "skein's shipped text", Proposed: true}
}

// A SkillPath is one [skills] key as written, and where.
type SkillPath struct {
	Key, Path, File string
	Line            int
}

// A SkillFinding is a [skills] entry check refuses, at its line.
type SkillFinding struct {
	Key, File string
	Line      int
	Text      string
}

func (f SkillFinding) String() string { return fmt.Sprintf("%s:%d: %s", f.File, f.Line, f.Text) }

// SkillsFindings refuses, in the order given, each entry whose key is no
// skill, whose path is absolute or climbs out with "..", and whose file the
// team repo does not hold: exists says whether a path, relative to the team
// repo's root and clean, names a file there.
func SkillsFindings(skills []SkillPath, exists func(rel string) bool) []SkillFinding {
	var out []SkillFinding
	for _, s := range skills {
		text := skillFault(s, exists)
		if text == "" {
			continue
		}
		out = append(out, SkillFinding{Key: s.Key, File: s.File, Line: s.Line, Text: "skills." + s.Key + ": " + text})
	}
	return out
}

func skillFault(s SkillPath, exists func(rel string) bool) string {
	switch {
	case !slices.Contains(SkillKeys(), s.Key):
		return fmt.Sprintf("not a skill skein ships a replaceable text for: it is one of %s", strings.Join(SkillKeys(), ", "))
	case s.Path == "":
		return "names no file: give a path in the team repo, or leave the key out for skein's text"
	case path.IsAbs(s.Path) || strings.HasPrefix(s.Path, `\`) || (len(s.Path) > 1 && s.Path[1] == ':'):
		return fmt.Sprintf("%q is absolute: give a path in the team repo, from its root", s.Path)
	case slices.Contains(strings.Split(strings.ReplaceAll(s.Path, `\`, "/"), "/"), ".."):
		return fmt.Sprintf("%q has a ..: give a path in the team repo, from its root, that does not climb", s.Path)
	case !exists(path.Clean(s.Path)):
		return fmt.Sprintf("%q is no file in the team repo", s.Path)
	}
	return ""
}
