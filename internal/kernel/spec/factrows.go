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
// newest Steps and Messages its Past holds, all of them for 0. Both under 0
// is WhereOnly.
type FactRead struct {
	Format, Steps, Messages int
}

// WhereOnly is r asking only where the record holds the file: the answer's
// Held has its Offset, and may have no State and no Past. It is what a
// feeder asks of a file it may have nothing to read of, since a Past is
// read from every table the file has rows in.
func (r FactRead) WhereOnly() FactRead { return FactRead{Format: r.Format, Steps: -1, Messages: -1} }

// AsksWhereOnly is whether r is a WhereOnly.
func (r FactRead) AsksWhereOnly() bool { return r.Steps < 0 && r.Messages < 0 }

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

// FactRows is a fleet's record as the feeders of its files write it.
// FactsHeld is where the record stopped reading a file, the parser's state
// there and what its rows hold before it, as read says (the offset alone
// for a FactRead.WhereOnly), false when it holds no state to go on from. PutFacts writes the notes and the sweeps in one transaction:
// each note moves its file from where the record holds it, so the same
// notes put again change nothing, and a note from past there is refused;
// a sweep marks each source it finds gone and drops its checkpoint, never a
// fact.
type FactRows interface { //nolint:iface // a port: database/store fills it and app/factfeed calls it, outside spec
	FactHolds
	PutFacts(ctx context.Context, project string, notes []FactNote, sweeps []FactSweep) (FactRound, error)
}

// FactHolds is the read half of FactRows, all a reader of the record may
// call: the view resumes from what the fleet's worker fed and writes none
// of it, since the record has one feeder.
type FactHolds interface {
	FactsHeld(ctx context.Context, project string, id transcriptfact.FileID, read FactRead) (transcriptfact.Held, bool, error)
}
