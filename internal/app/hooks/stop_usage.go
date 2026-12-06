package hooks

import "github.com/birdtable/skein/internal/kernel/spec"

// A Stop event carries the turn's four token counts, read from its
// transcript's tail (G-021): hooks carry none, and the transcript is
// cleaned after the runtime's cleanup period, so the spool keeps them. The
// counts are the last reply's, under data's "usage", named
// input, output, cache_read, cache_write. The read is the transcript
// reader's tail, the build's wired one, from the end back: it links no
// store and parses no history.
//
// It fails open (R9): a transcript that is not named, not wired, cannot be
// read or holds no reply, or a reader that panics, leaves the event with no
// counts, never zeros, and the event is written all the same.

// usageKey is the Stop line's data key the counts go under.
const usageKey = "usage"

// stopUsage puts the last reply's counts of the transcript at path on a
// Stop event's data, or nothing.
func stopUsage(d map[string]any, path string) {
	if path == "" {
		return
	}
	rd, err := spec.WiredTranscripts()
	if err != nil {
		return
	}
	addUsage(d, path, rd.ReadTail)
}

// addUsage is stopUsage with the tail read handed in: its error, a reply it
// did not find and its panic all leave d as it was.
func addUsage(d map[string]any, path string, tail func(path string, mode bool) (spec.TranscriptTail, error)) {
	defer func() { _ = recover() }() //nolint:errcheck // R9: a reader that panics leaves the event without counts
	t, err := tail(path, false)
	if err != nil || !t.HasUsage {
		return
	}
	d[usageKey] = map[string]any{
		"input": t.Usage.Input, "output": t.Usage.Output,
		"cache_read": t.Usage.CacheRead, "cache_write": t.Usage.CacheWrite,
	}
}
