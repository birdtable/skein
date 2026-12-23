// Package classes holds the roster's key classes, how a key merges across
// the levels: override, strictest, deny, grant, accumulate
// and locked. The key table (roster's keys.go) gives each key one.
package classes

import "strconv"

// A Class is how a key merges across the levels. The zero class is the one a
// key of the table that names none has.
type Class int

const (
	// Override is a value the most specific level that sets it wins.
	Override Class = iota
	// Strictest is a limit: the strictest (lowest) value of every level
	// wins, and no level can loosen it.
	Strictest
	// Grant is a list the most specific level replaces whole.
	Grant
	// Deny is a list every level adds to.
	Deny
	// Accumulate is a list each level appends to, general first.
	Accumulate
	// Locked is a value a more general level sets and no more specific
	// level may change. No key is locked.
	Locked
)

// names are the classes' words, in the Class order.
var names = [...]string{"override", "strictest", "grant", "deny", "accumulate", "locked"}

// All are the six classes, in their order.
func All() []Class { return []Class{Override, Strictest, Grant, Deny, Accumulate, Locked} }

// String is the class's word, "class(<n>)" for none of them.
func (c Class) String() string {
	if c < 0 || int(c) >= len(names) {
		return "class(" + strconv.Itoa(int(c)) + ")"
	}
	return names[c]
}

// Parse is the class a word names, and false for any other.
func Parse(word string) (Class, bool) {
	for i, n := range names {
		if n == word {
			return Class(i), true
		}
	}
	return 0, false
}
