package spec

import (
	"context"
	"time"
)

// A Store keeps the record (L2):
// its schema is the contract, and the embedded store on every machine and
// the fleet's central store fill the same slot. Declared with no
// implementation.
//
// Put, Claim, Query and Head are implemented on the
// embedded adapter. The others have one owner each, and an
// adapter returns ErrNotYet for the call:
//
//   - Append is a pass-through to facts/ledger's Append,
//     wired on the embedded adapter beside them: a call there,
//     never a second ledger writer.
//   - Tombstone is wired on the embedded adapter beside them: it takes the
//     erasure's sealed ledger line, as Append takes a line.
//   - Subscribe is its own change.
//   - Replicate is the Engine pair's.
//   - Anchor, on Export, is anchor/tsa, under the Store contract
//     suite.
//
// Each owner adds its case to the Store contract suite.
type Store interface {
	// Put writes facts read from source, idempotent by natural key, and
	// the cursor to resume that source from.
	Put(ctx context.Context, facts []Fact, source, cursor string) error
	// Claim records that source says field of entity is value, with how
	// sure it is.
	Claim(ctx context.Context, entity, field, value, source string, confidence Confidence) error
	// Append adds one ledger line and says where in the chain it went.
	Append(ctx context.Context, line []byte) (Head, error)
	// Head is the last link of a machine's chain.
	Head(ctx context.Context, machine string) (Head, error)
	// Query reads a view under a filter, one page at a time.
	Query(ctx context.Context, view string, filter map[string]string, page Page) (Rows, error)
	// Subscribe streams what matches filter after cursor, until ctx ends.
	Subscribe(ctx context.Context, filter map[string]string, cursor string) (<-chan Fact, error)
	// Replicate brings the store up to date with the one named from, after
	// cursor, and says where it got to.
	Replicate(ctx context.Context, from, cursor string) (next string, err error)
	// Tombstone makes the erasure line records, a sealed tombstone line of
	// the ledger: what it names is removed and the line is added, both or
	// neither, and it says where in the chain the line went.
	Tombstone(ctx context.Context, line []byte) (Head, error)
}

// A Fact is one thing read about an entity: what, where it came from and
// when.
type Fact struct {
	Entity string
	Field  string
	Value  string
	Source string
	At     time.Time
}

// A Head is one link of a machine's chain: the place in it and the hash
// that place holds.
type Head struct {
	Seq  uint64
	Hash string
}

// A Page asks for Limit rows after Cursor ("" for the first page).
type Page struct {
	Cursor string
	Limit  int
}

// Rows are one page of a view and the cursor of the next, "" at the end.
type Rows struct {
	Rows [][]string
	Next string
}
