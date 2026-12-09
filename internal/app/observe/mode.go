package observe

import "github.com/birdtable/skein/internal/kernel/spec"

// ModeNow is the permission mode session, the agent working in dir, was
// last seen in, read off its own transcript under homes through the wired
// transcript reader (spec.TranscriptReader): what a session started outside
// skein runs in. unread says why it is "", never a guess.
func ModeNow(homes []string, dir string, b *spec.Binding, session string) (mode, unread string) {
	rd, err := spec.WiredTranscripts()
	if err != nil {
		return "", "no transcript reader: " + err.Error()
	}
	transcript := ""
	if b != nil {
		transcript = b.Transcript
	}
	return rd.Mode(rd.Folders(homes, dir, transcript), session)
}
