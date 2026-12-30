package watch

// What the watch reads of an event's data. A worker keeps a day of a fleet's
// events between its rounds, and a row's data is most of the row, so what it
// keeps for the watch is the keys below and nothing else.

import "github.com/birdtable/skein/internal/kernel/spec"

// DataKeys are the keys of an event's data that Assess and Due read: a key
// they come to read is added here, which a test over the package's own
// source holds.
var DataKeys = []string{ //nolint:gochecknoglobals // a closed list, read only
	"background_tasks", "call", "decision", "finding", "from", "guard", "refused", "since",
	"target", "to", "tool", "type", "until", "why", spec.KeyQuestion,
	spec.KeyCheck, spec.KeyCheckAt, spec.KeyCheckPrompt, spec.KeyCheckDropped,
}

// Pare is e with only DataKeys of its data, in a map of its own: the
// findings Assess and Clocks make of it are the whole row's.
func Pare(e spec.SpoolEvent) spec.SpoolEvent {
	if len(e.Data) == 0 {
		return e
	}
	var kept map[string]any
	for _, k := range DataKeys {
		if v, ok := e.Data[k]; ok {
			if kept == nil {
				kept = make(map[string]any, len(DataKeys))
			}
			kept[k] = v
		}
	}
	e.Data = kept
	return e
}
