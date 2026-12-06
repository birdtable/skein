package transcript

import "github.com/birdtable/skein/internal/kernel/spec"

// Reader is the spec.TranscriptReader the view and the report call, which
// cmd/skein hands in.
type Reader struct{}

var _ spec.TranscriptReader = Reader{}

// NewCache is a NewCache with store where there is one.
func (Reader) NewCache(store spec.TranscriptStore) spec.TranscriptCache {
	c := NewCache()
	if store != nil {
		c.WithStore(store)
	}
	return c
}

// ReadTail is the package's ReadTail.
func (Reader) ReadTail(path string, mode bool) (spec.TranscriptTail, error) {
	return ReadTail(path, mode)
}

// SentText is the package's SentText.
func (Reader) SentText(f *spec.TranscriptFile, s spec.TranscriptSent) (string, bool) {
	return SentText(f, s)
}

// ReceivedText is the package's ReceivedText.
func (Reader) ReceivedText(f *spec.TranscriptFile, r spec.TranscriptReceived) (string, bool) {
	return ReceivedText(f, r)
}

// Dir is the package's Dir.
func (Reader) Dir(home, cwd string) string { return Dir(home, cwd) }

// CheckpointVersion is the package's CheckpointVersion.
func (Reader) CheckpointVersion() int { return CheckpointVersion }

// MaxSteps is the package's MaxSteps.
func (Reader) MaxSteps() int { return MaxSteps }

// MaxMessages is the package's MaxMessages.
func (Reader) MaxMessages() int { return MaxMessages }
