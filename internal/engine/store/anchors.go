//go:build cgo

package store

import (
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"

	redact "github.com/birdtable/skein/internal/kernel/redact"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// ErrRefusedAnchor is an anchors row the store does not take.
var ErrRefusedAnchor = fmt.Errorf("%w: the anchor row", spec.ErrRefusedRow)

var _ spec.AnchorRecord = (*Writer)(nil)

// anchorColumns are an anchors row's columns, as scanAnchor reads them.
const anchorColumns = `machine, anchored_at, seq, hash, anchor_kind, receipt_pointer, reason`

// PutAnchor writes row, made by the writer. The head it names must be a
// link of the machine's chain in this database, and the row holds either a
// receipt or the reason none came, never both.
func (w *Writer) PutAnchor(ctx context.Context, row spec.AnchorRow) error {
	if row.Machine == "" || row.Kind == "" || row.At.IsZero() || (row.Receipt == "") == (row.Reason == "") {
		return fmt.Errorf("%w: it names a machine, a time and a kind, and holds a receipt or a reason", ErrRefusedAnchor)
	}
	hash, err := hex.DecodeString(row.Head.Hash)
	if err != nil {
		return fmt.Errorf("%w: %s's head %d has a hash that is not hex", ErrRefusedAnchor, row.Machine, row.Head.Seq)
	}
	reason := redact.Shapes().String(row.Reason)
	return w.queue(ctx, func(ctx context.Context, tx *sql.Tx) error {
		var one int
		err := tx.QueryRowContext(ctx, `SELECT 1 FROM ledger WHERE machine = ? AND seq = ? AND hash = ?`,
			row.Machine, row.Head.Seq, hash).Scan(&one)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: %s's chain holds no line %d with that hash", ErrRefusedAnchor, row.Machine, row.Head.Seq)
		}
		if err != nil {
			return fmt.Errorf("find %s's ledger line %d: %w", row.Machine, row.Head.Seq, err)
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO anchors (`+anchorColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			row.Machine, row.At.UTC(), row.Head.Seq, hash, row.Kind, null(row.Receipt), null(reason))
		if err != nil {
			return fmt.Errorf("put %s's anchor of line %d: %w", row.Machine, row.Head.Seq, err)
		}
		return nil
	})
}

// AnchorState reads the database directly: machine's chain head and its
// newest anchors row.
func (w *Writer) AnchorState(ctx context.Context, machine string) (spec.AnchorState, error) {
	head, err := headOf(ctx, w.s.db, machine)
	if err != nil {
		return spec.AnchorState{}, err
	}
	state := spec.AnchorState{Head: head}
	last, err := scanAnchor(w.s.db.QueryRowContext(ctx,
		`SELECT `+anchorColumns+` FROM anchors WHERE machine = ?
			QUALIFY row_number() OVER (ORDER BY anchored_at DESC) <= 1`, machine))
	if errors.Is(err, sql.ErrNoRows) {
		return state, nil
	}
	if err != nil {
		return spec.AnchorState{}, fmt.Errorf("read %s's newest anchor: %w", machine, err)
	}
	state.Last = &last
	return state, nil
}

// Anchors reads the database directly: machine's anchors and gaps, oldest
// first.
func (w *Writer) Anchors(ctx context.Context, machine string) (out []spec.AnchorRow, err error) {
	rows, err := w.s.db.QueryContext(ctx,
		`SELECT `+anchorColumns+` FROM anchors WHERE machine = ? ORDER BY anchored_at`, machine)
	if err != nil {
		return nil, fmt.Errorf("read %s's anchors: %w", machine, err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		row, err := scanAnchor(rows)
		if err != nil {
			return nil, fmt.Errorf("read %s's anchors: %w", machine, err)
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

// scanAnchor reads one row of anchorColumns.
func scanAnchor(r interface{ Scan(...any) error }) (spec.AnchorRow, error) {
	var a spec.AnchorRow
	var hash []byte
	var receipt, reason sql.NullString
	if err := r.Scan(&a.Machine, &a.At, &a.Head.Seq, &hash, &a.Kind, &receipt, &reason); err != nil {
		return spec.AnchorRow{}, err
	}
	a.At, a.Head.Hash = a.At.UTC(), hex.EncodeToString(hash)
	a.Receipt, a.Reason = receipt.String, reason.String
	return a, nil
}
