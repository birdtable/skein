package hooks

import "github.com/birdtable/skein/internal/kernel/spec"

// A Stop event says where its turn ended on a call a permission rule or the
// auto mode classifier refused: the tool, the rule and the time, under
// data's "refused", and nothing of the call. A hook's refusal is skein's own
// guard or the repo's, already recorded, and a person's needs no telling.
//
// It fails open (R9) as stopUsage does.

// refusedKey is the Stop line's data key.
const refusedKey = "refused"

// stopRefusal puts the refused call the transcript at path ends on on a
// Stop event's data, or nothing.
func stopRefusal(d map[string]any, path string) {
	if path == "" {
		return
	}
	rd, err := spec.WiredTranscripts()
	if err != nil {
		return
	}
	addRefusal(d, path, rd.LastRefusal)
}

// addRefusal is stopRefusal with the read handed in: its error and its
// panic leave d as it was.
func addRefusal(d map[string]any, path string, last func(path string) (spec.RefusedCall, bool, error)) {
	defer func() { _ = recover() }() //nolint:errcheck // R9: a reader that panics leaves the event without it
	r, ok, err := last(path)
	if err != nil || !ok {
		return
	}
	d[refusedKey] = map[string]any{"tool": r.Tool, "rule": r.Rule, "at": r.At.UTC()}
}
