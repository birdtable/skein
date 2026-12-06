// Package contract is what other packages take from domain/governance:
// the content classes a field of the record is kept
// at, and the Tag a field carries. Everything that applies, stores or
// checks a class imports this one type rather than a string. It imports
// only the standard library and internal/kernel.
package contract

import (
	"fmt"

	"github.com/birdtable/skein/internal/kernel/nearest"
)

// A Class is how much of a field's content the record keeps. The four are
// ordered from most kept to least, so a greater Class keeps more: Full >
// Redacted > Hash > Pointer. The zero Class is none of them, so a field no
// one tagged is never read as one.
type Class uint8

// The four classes, least kept first, so the order of the values is the
// order of what they keep.
const (
	// Pointer keeps where the content is and nothing of it.
	Pointer Class = iota + 1
	// Hash keeps a digest of the content, enough to say it is the same.
	Hash
	// Redacted keeps the content with what must not be kept taken out.
	Redacted
	// Full keeps the content as it was.
	Full
)

// names are the classes' names, by value.
var names = [...]string{Pointer: "pointer", Hash: "hash", Redacted: "redacted", Full: "full"}

// Classes are the four, most kept first: full, redacted, hash, pointer.
func Classes() []Class { return []Class{Full, Redacted, Hash, Pointer} }

// Valid is whether c is one of the four.
func (c Class) Valid() bool { return c >= Pointer && c <= Full }

// String is the class's name, as skein.toml writes it.
func (c Class) String() string {
	if !c.Valid() {
		return fmt.Sprintf("class(%d)", uint8(c))
	}
	return names[c]
}

// Keeps is whether c keeps at least what o keeps: Full keeps every class's
// content, Pointer only its own.
func (c Class) Keeps(o Class) bool { return c.Valid() && o.Valid() && c >= o }

// ParseClass is the class named s, exactly one of the four names. Any other
// name is refused, with the nearest of the four when one is close.
func ParseClass(s string) (Class, error) {
	for _, c := range Classes() {
		if names[c] == s {
			return c, nil
		}
	}
	known := make([]string, 0, len(names))
	for _, c := range Classes() {
		known = append(known, names[c])
	}
	if near := nearest.Name(s, known); near != "" {
		return 0, fmt.Errorf("%q is not a class: one of full, redacted, hash, pointer. Did you mean %s?", s, near)
	}
	return 0, fmt.Errorf("%q is not a class: one of full, redacted, hash, pointer", s)
}

// MarshalText is the class's name, so a class is written as skein.toml
// and JSON write it.
func (c Class) MarshalText() ([]byte, error) {
	if !c.Valid() {
		return nil, fmt.Errorf("%s is not one of the four classes", c)
	}
	return []byte(names[c]), nil
}

// UnmarshalText reads a class by its name, as ParseClass does.
func (c *Class) UnmarshalText(b []byte) error {
	v, err := ParseClass(string(b))
	if err != nil {
		return err
	}
	*c = v
	return nil
}

// A Tag is what a field of the record carries: the class it is kept at,
// and the region it may be kept in, "" for none named.
type Tag struct {
	Class  Class  `json:"class"`
	Region string `json:"region,omitempty"`
}
