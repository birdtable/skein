package spec

// An Export is the slot a store's chain leaves the machine through:
// the anchor that proves a head existed by a time. Declared
// with no implementation.
type Export interface {
	Anchor
}
