package wire

// What the view and the report read of the runtime's transcripts (#841):
// the parser's reader, handed in, so neither names the runtime.

import (
	"github.com/birdtable/skein/internal/adapters/runtime/claude/transcript"
	"github.com/birdtable/skein/internal/kernel/spec"
)

func wireTranscript() {
	spec.RegisterTranscripts(transcript.Reader{})
}
