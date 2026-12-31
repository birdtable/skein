package dir

// A cd's folder is read from its text, which holds only while the shell reads
// it as text: physical mode takes a link and a .. another way, and CDPATH
// sends a name to another folder. Which command each reaches is not followed:
// after such a cd the folder stays the one the text names, and is said unknown.

import (
	"slices"
	"strings"

	"github.com/birdtable/go-shell/shell/bash"
)

// cdAside is why a cd of the line said may not go where its text says, "" when
// nothing on the line says so: physical is for every cd, named only for one to a
// name that is not a whole path.
func cdAside(said bash.Line) (physical, named string) {
	if slices.ContainsFunc(said.Assignments, func(a bash.Assign) bool {
		value, known := a.Value.Value()
		return strings.EqualFold(assigned(a), "CDPATH") && (!known || value != "")
	}) {
		named = "CDPATH changes where cd goes"
	}
	if turnsOn(said, "P", "physical") {
		physical = "the shell's physical mode changes where cd goes"
	}
	return physical, named
}

// turnsOn is whether the line said turns on the shell's option letter, or long as its long name is:
// by set, shopt, a shell's own options, or SHELLOPTS, which a shell takes them from.
func turnsOn(said bash.Line, letter, long string) bool {
	return slices.ContainsFunc(said.Options, func(o bash.Option) bool {
		name, known := o.Name.Value()
		return known && (name == letter || name == long) && o.State != bash.StateOff
	}) || slices.ContainsFunc(said.Assignments, func(a bash.Assign) bool {
		value, known := a.Value.Value()
		return strings.EqualFold(assigned(a), "SHELLOPTS") && (!known || slices.Contains(strings.Split(value, ":"), long))
	})
}

// assigned is the name a gives a value, as written where it is not known.
func assigned(a bash.Assign) string {
	if name, known := a.Name.Value(); known {
		return name
	}
	name, _, _ := strings.Cut(a.Name.Written, "=")
	return strings.Trim(name, `'"+`)
}
