// Package fake is the operator channel a test uses: it records what it is
// sent and sends nothing.
package fake

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Fake records each note sent, with its route and buttons, or fails with
// Err.
type Fake struct {
	Sent    []spec.Note
	To      []spec.Route
	Buttons [][]spec.Button
	Err     error
}

// Name is fake.
func (*Fake) Name() string { return "fake" }

// Routes is the one route a Fake has.
func (*Fake) Routes() []spec.Route { return []spec.Route{{Kind: "fake"}} }

// Send records note, or fails with Err.
func (f *Fake) Send(_ context.Context, route spec.Route, note spec.Note, buttons []spec.Button) (spec.Delivery, error) {
	if f.Err != nil {
		return spec.Delivery{}, f.Err
	}
	f.Sent = append(f.Sent, note)
	f.To = append(f.To, route)
	f.Buttons = append(f.Buttons, buttons)
	return spec.Delivery{Route: route}, nil
}
