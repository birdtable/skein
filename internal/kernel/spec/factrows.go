package spec

import (
	"context"
	"time"

	transcriptfact "github.com/birdtable/skein/internal/kernel/fact"
)

// A FactNote is what a feeder read of one file at Path, from From to To:
// its facts, and the parser's state at To in its checkpoint Format, nil for
// none.
type FactNote struct {
	ID       transcriptfact.FileID
	Path     string
	From, To int64
	State    []byte
	Format   int
	Facts    transcriptfact.Facts
}

// A FactRead is how a parser goes on from a file's rows: its checkpoint
// Format, a checkpoint of another being none, and how many of the file's
// newest Steps and Messages its Past holds, all of them for 0.
type FactRead struct {
	Format, Steps, Messages int
}

// A FactSweep is a walk on Machine of the folders Under that listed them
// whole at At: every live source of Machine under them not in Seen is one
// that went.
type FactSweep struct {
	Machine string
	Seen    []transcriptfact.FileID
	Under   []string
	At      time.Time
}

// A FactRefused is a note the store did not write, and where it holds the
// note's file: its feeder reads the file again from there.
type FactRefused struct {
	ID transcriptfact.FileID
	At int64
}

// A FactRound is what one PutFacts did with its notes: those it wrote, or
// found written as far already, and those it refused.
type FactRound struct {
	Written []transcriptfact.FileID
	Refused []FactRefused
}

// A FactHolder is a fleet's record as a reader of its files goes on from
// it: FactsHeld is where the record stopped reading a file, the parser's
// state there and what its rows hold before it, as read says, false when it
// holds no state to go on from. It writes nothing.
type FactHolder interface { //nolint:iface // a port: engine/store fills it and the view calls it, outside spec
	FactsHeld(ctx context.Context, project string, id transcriptfact.FileID, read FactRead) (transcriptfact.Held, bool, error)
}

// FactRows is a fleet's record as the feeders of its files write it, and
// as FactHolder holds it. PutFacts writes the notes and the sweeps in one transaction:
// each note moves its file from where the record holds it, so the same
// notes put again change nothing, and a note from past there is refused;
// a sweep marks each source it finds gone and drops its checkpoint, never a
// fact.
type FactRows interface { //nolint:iface // a port: engine/store fills it and app/factfeed calls it, outside spec
	FactHolder
	PutFacts(ctx context.Context, project string, notes []FactNote, sweeps []FactSweep) (FactRound, error)
}
