package compat

import (
	"fmt"
	"strings"
)

// Event is every difference between two versions of the event envelope's
// JSON Schema (002 D11), classed as JSONSchema classes any schema's: a key
// removed, retyped or made required breaks a reader or a writer of the old
// version, and a new optional key only adds (#2763). The caller hands it
// the envelope schema of each version as the generator writes it, the
// frozen version's copy and the current one.
//
// One rule is the envelope's own, from D11's reading rules: a reader keeps
// an event of a kind it does not know as native, so a value added to the
// kind list is additive even where the schema writes the list closed. A
// kind removed stays breaking.
func Event(old, next []byte) (Verdict, error) {
	v, err := JSONSchema(old, next)
	if err != nil {
		return Verdict{}, fmt.Errorf("the event envelope: %w", err)
	}
	for i, c := range v.Changes {
		if c.Kind == "enum value added" && strings.HasPrefix(c.Pointer+"/", kindPointer+"/") {
			v.Changes[i].Class = Additive
			v.Changes[i].Kind = "kind added, read as native by an older reader"
		}
	}
	return v, nil
}

// kindPointer is where the envelope's schema declares the event's kind.
const kindPointer = "/properties/kind"
