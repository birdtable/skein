//go:build cgo

package store

// An erasure of a piece of content: the piece's row removed, its row of the
// record's tombstones written, and the erasure's ledger line taken into its
// machine's chain, all in one transaction, so none of the three is there
// without the others. The line comes sealed, as Append takes one: the
// ledger's Tombstone makes it, and the tombstones row is read from it, so
// the row and the line say the same. Rows that name the piece by its digest
// (events.data_digest) keep the digest, and the same bytes captured again
// are held again. A piece a ledger row names is that line's payload, which
// the chain check reads, so it is never removed.

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// ErrKeptForChain is an erasure of a piece that is a ledger line's payload:
// the piece is kept, since the chain check reads it, and nothing is written.
var ErrKeptForChain = errors.New("kept: a ledger line's payload, which the chain check reads")

// What a tombstone line names to erase a piece of content, and the codes'
// alphabet: why is a code, never text.
const (
	actionTombstone = "tombstone"
	kindContent     = "content"
	fieldBytes      = "bytes"
	keptDigest      = "digest"
	codeLetters     = "abcdefghijklmnopqrstuvwxyz_"
)

// A tombstoneLine is what an erasure's ledger line says of what it erases.
type tombstoneLine struct {
	Action     string `json:"action"`
	EntityKind string `json:"entity_kind"`
	EntityID   string `json:"entity_id"`
	Field      string `json:"field"`
	Why        string `json:"why"`
	By         string `json:"by"`
	Kept       string `json:"kept"`
	Removed    string `json:"removed_digest"`
}

// readTombstone is what l says it erases, refused unless it is a tombstone
// line of one piece of content: content's bytes, named by the piece's
// digest, with a why that is a code and a role that erased it, and, where
// it keeps the digest, that same digest.
func readTombstone(l sealedLine) (tombstoneLine, error) {
	var t tombstoneLine
	if err := json.Unmarshal(l.payload, &t); err != nil {
		return t, fmt.Errorf("%w: a tombstone line: %w", ErrRefusedLine, err)
	}
	digest, err := hex.DecodeString(t.EntityID)
	switch {
	case t.Action != actionTombstone:
		return t, fmt.Errorf("%w: a line of action %q is no tombstone", ErrRefusedLine, t.Action)
	case t.EntityKind != kindContent || t.Field != fieldBytes:
		return t, fmt.Errorf("%w: the store erases content's bytes, not %q's %q", ErrRefusedLine, t.EntityKind, t.Field)
	case err != nil || len(digest) != sha256.Size || t.EntityID != hex.EncodeToString(digest):
		return t, fmt.Errorf("%w: a piece of content is named by its sha256 in lowercase hex", ErrRefusedLine)
	case t.Why == "" || strings.Trim(t.Why, codeLetters) != "":
		return t, fmt.Errorf("%w: a tombstone's why is a code, never text", ErrRefusedLine)
	case t.By == "":
		return t, fmt.Errorf("%w: a tombstone names nobody who erased", ErrRefusedLine)
	case t.Kept == keptDigest && t.Removed != t.EntityID:
		return t, fmt.Errorf("%w: the digest kept is not the erased piece's", ErrRefusedLine)
	}
	return t, nil
}

// tombstoneWrite is Tombstone's write: the piece line names removed, line
// taken into its chain and the tombstones row written, and head set to
// where the line went.
func tombstoneWrite(line []byte, head *spec.Head) write {
	return func(ctx context.Context, tx *sql.Tx) error {
		l, err := readSealed(line)
		if err != nil {
			return err
		}
		t, err := readTombstone(l)
		if err != nil {
			return err
		}
		if err := mayGo(ctx, tx, t.EntityID); err != nil {
			return err
		}
		if err := appendWrite(line, head)(ctx, tx); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM content WHERE digest = ?`, t.EntityID); err != nil {
			return fmt.Errorf("remove the content %s: %w", t.EntityID, err)
		}
		// The line's hash names this one erasure, so it is the row's id.
		if _, err := tx.ExecContext(ctx, `INSERT INTO tombstones
			(id, entity_kind, entity_id, field, why, "by", "at", kept, ledger_machine, ledger_seq)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			l.hash, t.EntityKind, t.EntityID, t.Field, t.Why, t.By, l.row.at.UTC(), t.Kept, l.row.machine, l.row.seq); err != nil {
			return fmt.Errorf("record the erasure of the content %s: %w", t.EntityID, refusedRow(err))
		}
		return nil
	}
}

// mayGo is nil where the piece digest is held and no ledger row names it.
func mayGo(ctx context.Context, tx *sql.Tx, digest string) error {
	var held bool
	if err := tx.QueryRowContext(ctx, `SELECT count(*) > 0 FROM content WHERE digest = ?`, digest).Scan(&held); err != nil {
		return fmt.Errorf("look for the content %s: %w", digest, err)
	}
	if !held {
		return fmt.Errorf("%w: no content %s is held to erase", ErrRefusedLine, digest)
	}
	var machine string
	var seq uint64
	// The digest's bytes, as the ledger keeps them, so the column is matched
	// as it is and not turned to hex row by row; content's check held it to
	// lowercase hex above.
	err := tx.QueryRowContext(ctx, `SELECT machine, seq FROM ledger WHERE payload_digest = ?
		QUALIFY row_number() OVER (ORDER BY machine, seq) <= 1`, unhex(digest)).Scan(&machine, &seq)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return nil
	case err != nil:
		return fmt.Errorf("look for ledger lines naming the content %s: %w", digest, err)
	}
	return fmt.Errorf("the content %s is %w (%s's line %d)", digest, ErrKeptForChain, machine, seq)
}
