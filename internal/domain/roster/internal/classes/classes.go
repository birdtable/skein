// Package classes holds the roster's key classes, how a key merges across
// the levels: override, strictest, deny, grant, accumulate
// and locked. internal/config's key table still declares its own, under
// the older names Scalar and Ceiling;
// Legacy reads those names in these words, so the key table's
// golden already prints them.
package classes

import "strconv"

// A Class is how a key merges across the levels. The first five hold the
// values internal/config's Class gives them today, so the zero class is
// still the one a key without a class has.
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

// legacy are internal/config's class names, each the class it is now.
var legacy = map[string]Class{"Scalar": Override, "Ceiling": Strictest, "Grant": Grant, "Deny": Deny, "Accumulate": Accumulate}

// Legacy is the class an internal/config class name is, and false for a
// name config does not declare.
func Legacy(name string) (Class, bool) {
	c, ok := legacy[name]
	return c, ok
}
