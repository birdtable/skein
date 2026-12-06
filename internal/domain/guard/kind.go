package guard

// Whether a tool-call guard fails open or closed is its kind, declared when
// the guard is built, so how it fails is a value a test can read rather than a
// convention. A Closed guard refuses when it cannot decide;
// an Open one records what it could not read and allows.

// A Kind is how a tool-call guard fails. It counts from 1, so the zero value
// is KindUnset and is not a kind a Tool can be built with.
type Kind int

const (
	// KindUnset is the zero Kind: a guard that never declared one.
	KindUnset Kind = iota
	// Closed refuses when it cannot decide (the push and deploy gate, ask).
	Closed
	// Open allows and records what it could not read.
	Open
)

// String is the kind as a word.
func (k Kind) String() string {
	switch k {
	case Closed:
		return "closed"
	case Open:
		return "open"
	}
	return "unset"
}
