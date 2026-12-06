package spec

import (
	"errors"
	"time"
)

// The Tracker and CI slots: where work items and proofs come from, read
// by cursor. They are two slots: a tracker has no Runs, and an adapter that is both fills
// both. The core calls them and compiles without a filler.
// Interfaces only: no adapter, no behaviour.

// ErrUnread is what a Tracker, a CI, a Template or an Accounts reader returns for what it could not
// read. It is never an empty answer (R5): an unread source says so, and wraps this with why.
var ErrUnread = errors.New("unread")

// A Cursor is where a Source resumes: its own opaque word, "" for the start.
type Cursor string

// A WorkItem is one ticket as a tracker showed it. The title is kept as a digest, never
// as itself.
type WorkItem struct {
	ExternalID      string
	TitleHash       string
	State           string // as the tracker wrote it
	ExternalVersion string
	ReadAt          time.Time
}

// A Proof is one run of a check as its CI reported it. A Verdict is "pass", "fail" or
// "unread"; a missing check is never a pass.
type Proof struct {
	Tree     string // the tree digest the check ran on
	Claim    string
	Verdict  string
	Checker  string // the checker's id
	Evidence string // a pointer to the evidence, not the evidence
}

// A FieldSpec is one field a pattern's tickets carry: its name and the kind of value.
type FieldSpec struct {
	Name string
	Kind string
}

// A Tracker reads work items from a ticket system, and holds no credential skein can see (R6).
type Tracker interface {
	// Items returns the work items changed since cursor and the cursor to resume from. The
	// same cursor gives the same answer.
	Items(cursor Cursor) ([]WorkItem, Cursor, error)
	// Fields returns the fields the named pattern's tickets carry.
	Fields(pattern string) ([]FieldSpec, error)
	// WriteBack sets item's status in the tracker.
	WriteBack(item WorkItem, status string) error
}

// A CI reads the proofs a CI reported.
type CI interface {
	// Runs returns the proofs reported since cursor and the cursor to resume from.
	Runs(cursor Cursor) ([]Proof, Cursor, error)
}
