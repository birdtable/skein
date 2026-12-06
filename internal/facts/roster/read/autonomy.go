package read

// autonomy names the level of autonomy an agent runs at: one of the project's
// [levels.<name>], set in skein.toml for the
// project and in a kind's file so a reviewer kind can sit at a
// lower level than the builders. The narrowest file that names one wins.
// Absent everywhere is the base level, which asks for everything, so a
// roster that says nothing is the strictest it can be (11.2).

import (
	"fmt"

	"github.com/birdtable/skein/internal/kernel/nearest"
)

// KeyAutonomy is the key that names a level.
const KeyAutonomy = "autonomy"

// BaseLevel is the level of a roster that names none: it asks for
// everything.
const BaseLevel = "base"

// An Autonomy is the level one file names, or, resolved, the level an agent
// runs at. Base is true when no file named one; At is then the zero Source.
type Autonomy struct {
	Level string
	At    Source
	Base  bool
}

// AutonomyOf reads the top-level autonomy of src, the file shown as show at
// level (project or kind). A file without it is Base. A value that is not
// a level's name in quotes is a finding, and the file reads as Base.
func AutonomyOf(level, show string, src []byte) (Autonomy, []Finding, error) {
	m, err := Tree(show, src)
	if err != nil {
		return Autonomy{}, nil, err
	}
	v, ok := m[KeyAutonomy]
	if !ok {
		return Autonomy{Level: BaseLevel, Base: true}, nil, nil
	}
	at := Source{Level: level, File: show, Line: lineOf(keyLines(src), KeyAutonomy)}
	name, ok := v.(string)
	if !ok || name == "" {
		return Autonomy{Level: BaseLevel, Base: true}, []Finding{{At: at, Key: KeyAutonomy,
			Text: `autonomy: a level's name in quotes, one of the roster's [levels.<name>], such as "supervised"`}}, nil
	}
	return Autonomy{Level: name, At: at}, nil, nil
}

// ResolveAutonomy is the level an agent runs at, from its files broadest
// first (project, then kind): the narrowest that names a level wins, and
// none naming one is the base level.
func ResolveAutonomy(files ...Autonomy) Autonomy {
	out := Autonomy{Level: BaseLevel, Base: true}
	for _, f := range files {
		if !f.Base {
			out = f
		}
	}
	return out
}

// CheckAutonomy is a finding when a names a level the roster's levels do
// not hold, at the line that names it; the base level needs no table.
func CheckAutonomy(a Autonomy, levels []Level) []Finding {
	if a.Base || a.Level == BaseLevel {
		return nil
	}
	names := make([]string, 0, len(levels))
	for _, l := range levels {
		if l.Name == a.Level {
			return nil
		}
		names = append(names, l.Name)
	}
	why := fmt.Sprintf("autonomy: %q is not one of the roster's levels", a.Level)
	if len(names) == 0 {
		why += ": skein.toml has no [levels.<name>]"
	} else if near := nearest.Name(a.Level, names); near != "" {
		why += fmt.Sprintf(". Did you mean %s?", near)
	}
	return []Finding{{At: a.At, Key: KeyAutonomy, Text: why}}
}
