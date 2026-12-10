package spec

import (
	"context"
	"fmt"
)

// EngineReadings is the Engine's keeping of each fleet's reading, as the
// engine's client implements it: the worker puts one after a round, a caller
// reads the last whole one with its age (R5: none, stale and unread stay as
// the Engine said them). A socket that does not answer is ErrEngineDown.
type EngineReadings interface {
	PutReading(ctx context.Context, m EngineReadingPut) error
	Reading(ctx context.Context, project string) (EngineReading, error)
}

// UnwiredReadings is an EngineReadings with no engine to ask: each call is
// ErrEngineDown, never a reading that says none.
type UnwiredReadings struct{}

var _ EngineReadings = UnwiredReadings{}

func (UnwiredReadings) down() error { return fmt.Errorf("%w: none is wired", ErrEngineDown) }

// PutReading is EngineReadings'.
func (u UnwiredReadings) PutReading(context.Context, EngineReadingPut) error { return u.down() }

// Reading is EngineReadings'.
func (u UnwiredReadings) Reading(context.Context, string) (EngineReading, error) {
	return EngineReading{}, u.down()
}
