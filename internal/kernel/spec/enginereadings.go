package spec

import "context"

// EngineReadings is the Engine's keeping of each fleet's reading, as the
// engine's client implements it: the worker puts one after a round, a caller
// reads the last whole one with its age (R5: none, stale and unread stay as
// the Engine said them).
type EngineReadings interface {
	PutReading(ctx context.Context, m EngineReadingPut) error
	Reading(ctx context.Context, project string) (EngineReading, error)
}
