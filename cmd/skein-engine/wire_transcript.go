package main

// What the door reads of the runtime's transcripts for the morning report:
// the messages each session sent (#407), read here so the report's process
// parses none. The parser's reader, handed in, so the door names no runtime.

import (
	"github.com/birdtable/skein/internal/adapters/runtime/claude/transcript"
	"github.com/birdtable/skein/internal/kernel/spec"
)

func init() { //nolint:gochecknoinits // registers the adapter, one file per adapter (X-193)
	spec.RegisterTranscripts(transcript.Reader{})
}
