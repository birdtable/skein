// Package strictest resolves the roster's strictest keys: a
// limit every level may set and none may loosen, so the strictest value of
// every level that sets it wins. A cap, a context or message budget and a
// kind's max are strictest at their lowest; a memory floor, the memory a
// machine keeps free, is strictest at its highest. One function resolves
// them all, and one table says which keys are strictest and which way.
package strictest

import (
	"cmp"
	"slices"
)

// A Direction is which end of a key's values is the strict one.
type Direction int

const (
	// Lowest is a limit whose lowest value is the strictest: a cap.
	Lowest Direction = iota
	// Highest is a floor whose highest value is the strictest: memory kept
	// free.
	Highest
)

// The strictest keys, by their names in skein.toml and machine.toml.
const (
	KeyCap           = "cap"
	KeyContextMax    = "context_max"
	KeyMessageMax    = "message_max"
	KeyMessageCeil   = "message_ceiling"
	KeyMax           = "max"
	KeyFloorMin      = "floor_min"
	KeyFloorFraction = "floor_fraction"
)

// Keys are the strictest keys and their directions: the caps and budgets
// at their lowest, the memory floors at their highest.
func Keys() map[string]Direction {
	return map[string]Direction{
		KeyCap: Lowest, KeyContextMax: Lowest, KeyMessageMax: Lowest, KeyMessageCeil: Lowest, KeyMax: Lowest,
		KeyFloorMin: Highest, KeyFloorFraction: Highest,
	}
}

// Is is whether key is a strictest key, and its direction.
func Is(key string) (Direction, bool) {
	d, ok := Keys()[key]
	return d, ok
}

// A Value is one level's setting of a key: the level, as config names it
// (machine, project, kind, agent), and the number it set.
type Value[T cmp.Ordered] struct {
	Level string
	V     T
}

// A Result is a key resolved over its levels: the value that wins, the
// index of the level that set it, and the indexes of the levels that tried
// to loosen what a more general level had set, which a finding names. Set
// is false when no level set the key.
type Result[T cmp.Ordered] struct {
	V        T
	From     int
	Loosened []int
	Set      bool
}

// Resolve is the strictest of vs, which run general first, in direction d.
// A tie keeps the more general level's: a more specific level that repeats
// a limit has not set it. A level looser than the strictest before it is
// in Loosened, and changes nothing.
func Resolve[T cmp.Ordered](d Direction, vs []Value[T]) Result[T] {
	var r Result[T]
	for i, v := range vs {
		switch {
		case !r.Set:
			r = Result[T]{V: v.V, From: i, Set: true}
		case stricter(d, v.V, r.V):
			r.V, r.From = v.V, i
		case stricter(d, r.V, v.V):
			r.Loosened = append(r.Loosened, i)
		}
	}
	return r
}

// stricter is whether a is stricter than b in direction d.
func stricter[T cmp.Ordered](d Direction, a, b T) bool {
	if d == Highest {
		return a > b
	}
	return a < b
}

// Names are the strictest keys, sorted, for a message that lists them.
func Names() []string {
	out := make([]string, 0, len(Keys()))
	for k := range Keys() {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}
