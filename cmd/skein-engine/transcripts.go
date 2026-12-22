package main

// The transcript reader skein-engine reads each agent's context with, for
// the CLI that asks it (spec.EngineContextsPath): the parser's reader,
// handed in, so the door names no runtime. It keeps a memo of each
// transcript's rise between rounds, so a round reads what each file gained.

import (
	"github.com/birdtable/skein/internal/adapters/runtime/claude/transcript"
	"github.com/birdtable/skein/internal/kernel/spec"
)

func init() { wireTranscripts() } //nolint:gochecknoinits // registers the adapter, one file per adapter (X-193)

func wireTranscripts() {
	spec.RegisterTranscripts(transcript.Reader{Rises: &transcript.Rises{}})
}
