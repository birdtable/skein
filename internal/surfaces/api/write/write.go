// Package write is the Write API: a custom event
// from a session, the facts of a Source adapter, and every fleet action a
// form takes, through the same path the CLI's apply takes (ruling 80), so R1
// and R3 hold whatever the form. Its shapes are fixed now so the OpenAPI
// document, the generated types and the terminal app compile against the
// final signatures; every call returns NotServed (notserved.go).
package write

import (
	"context"
	"encoding/json"

	"github.com/birdtable/skein/internal/domain/words"
	"github.com/birdtable/skein/internal/plan"
)

// API is the Write API. Record and Facts are idempotent by natural key, so a
// call sent again lands once.
type API interface {
	// Record is a custom event: `skein record` from a session is this call.
	// It gives the event's place in its source, or a refusal with its reason
	// where the kind is reserved or the keys are not the caller's.
	Record(ctx context.Context, kind Kind, fields Fields, keys Keys) (Position, error)
	// Facts are a Source adapter's facts after cursor, and where the last of
	// them landed.
	Facts(ctx context.Context, source string, cursor Cursor, facts []Fact) (Position, error)
	// Command is one fleet action, planned, and applied only where it says so
	// (R1).
	Command(ctx context.Context, c Command) (Outcome, error)
}

// Kind is a namespaced event kind (ruling 7): "acme.deploy", never one of
// skein's own.
type Kind string

// Fields are an event's fields as JSON, up to 8 KiB; anything larger goes by
// its blob's digest.
type Fields json.RawMessage

// Keys are the keys the caller holds. From a session they are taken from
// its environment, and one that is not the caller's is refused.
type Keys struct {
	Session, Run, Step, Project, Agent string
}

// Position is where an event landed: its (source_id, at_offset).
type Position struct {
	SourceID string
	AtOffset int64
}

// Cursor is how far a source has been read, in the source's own terms.
type Cursor string

// A Fact is one event a Source adapter read.
type Fact struct {
	Kind   Kind
	Fields Fields
	Keys   Keys
}

// Command is one of the CLI's fleet actions (ruling 80), a closed word,
// with the arguments the CLI takes. Apply false is the dry run. Answer and
// approve are not here: they are the Approvals API's.
type Command struct {
	Action words.Action
	Args   []string
	Apply  bool
}

// Outcome is what the action came to. Exit is the CLI's exit code. Plan is
// the planned actions as data, each with its reason, a refusal among them
// with its own. Lines are the CLI's rendering of it, for a terminal only:
// a form reads Plan.
type Outcome struct {
	Exit  int
	Plan  plan.Plan
	Lines []string
}
