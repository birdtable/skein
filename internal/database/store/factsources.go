//go:build cgo

package store

// A fleet's record as the feeders of its files write it, the index's
// rounds on DuckDB: a file is a source row on the machine that read it,
// keyed by its device and inode while it lives, where the record stopped
// reading it, and the parser's checkpoint there; its facts are the rows of
// the record's tables, each written so that the same fact put again keeps
// its row as it was.

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	transcriptfact "github.com/birdtable/skein/internal/kernel/fact"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// stateMax is the most of a parser's state a checkpoint keeps, the
// record's own bound: a larger one is no checkpoint, and its file is read
// again from its start.
const stateMax = 256 << 10

// a live source of a file, as the record holds it.
type heldSource struct {
	id, offset int64
	headLen    int
	headSum    []byte
}

// FactsHeld is spec.FactRows' FactsHeld: one read of the file's source, its
// checkpoint and, for a transcript, the Past of its rows, at one snapshot. A
// read of where alone is one statement, and reads no state.
func (w *Writer) FactsHeld(ctx context.Context, project string, id transcriptfact.FileID, read spec.FactRead) (_ transcriptfact.Held, _ bool, err error) {
	if project == "" {
		return transcriptfact.Held{}, false, errNoProject
	}
	if err := id.Validate(); err != nil {
		return transcriptfact.Held{}, false, err
	}
	if read.AsksWhereOnly() {
		return w.heldWhere(ctx, project, id, read.Format)
	}
	tx, err := w.s.db.BeginTx(ctx, nil) // DuckDB takes no read-only transaction; this one writes nothing
	if err != nil {
		return transcriptfact.Held{}, false, err
	}
	defer func() { err = errors.Join(err, tx.Rollback()) }()
	var src heldSource
	var format sql.NullInt64
	var state []byte
	err = tx.QueryRowContext(ctx, `SELECT s.id, s."offset", s.head_len, s.head_sum, k.format, k.state
		FROM sources s LEFT JOIN checkpoints k ON k.source_id = s.id
		WHERE s.machine = ? AND s.dev = ? AND s.ino = ? AND s.gone_at IS NULL`,
		id.Machine, int64(id.Dev), int64(id.Ino)).Scan(&src.id, &src.offset, &src.headLen, &src.headSum, &format, &state) //nolint:gosec // a device and an inode fit in a BIGINT
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return transcriptfact.Held{}, false, nil
	case err != nil:
		return transcriptfact.Held{}, false, fmt.Errorf("read where %s's record holds the file: %w", project, err)
	case !id.Matches(src.headLen, src.headSum), src.offset > id.Size:
		return transcriptfact.Held{}, false, nil // another file under the inode, or one cut short: read from its start
	case !format.Valid || int(format.Int64) != read.Format || state == nil:
		return transcriptfact.Held{}, false, nil
	}
	held := transcriptfact.Held{State: state, Offset: src.offset}
	if kindOf(id) != transcriptfact.SourceTranscript {
		return held, true, nil // a Past is a transcript's rows; another source goes on from its state alone
	}
	if held.Past, err = pastOf(ctx, tx, src.id, read); err != nil {
		return transcriptfact.Held{}, false, err
	}
	return held, true, nil
}

// heldWhere is where the record holds the file, by the same rules as the
// whole read: the file of its head, no shorter than its offset, with a
// checkpoint of format.
func (w *Writer) heldWhere(ctx context.Context, project string, id transcriptfact.FileID, format int) (transcriptfact.Held, bool, error) {
	var src heldSource
	err := w.s.db.QueryRowContext(ctx, `SELECT s."offset", s.head_len, s.head_sum
		FROM sources s JOIN checkpoints k ON k.source_id = s.id
		WHERE s.machine = ? AND s.dev = ? AND s.ino = ? AND s.gone_at IS NULL AND k.format = ?`,
		id.Machine, int64(id.Dev), int64(id.Ino), format).Scan(&src.offset, &src.headLen, &src.headSum) //nolint:gosec // as in FactsHeld
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return transcriptfact.Held{}, false, nil
	case err != nil:
		return transcriptfact.Held{}, false, fmt.Errorf("read where %s's record holds the file: %w", project, err)
	case !id.Matches(src.headLen, src.headSum), src.offset > id.Size:
		return transcriptfact.Held{}, false, nil
	}
	return transcriptfact.Held{Offset: src.offset}, true, nil
}

// PutFacts is spec.FactRows' PutFacts: the sweeps and then each note, as
// the writer's intake (Writer.queueIntake), behind every request. A note
// from past where the record holds its file is refused, and one that ends
// where it holds it, or short of it, is written already.
//
// One put is taken in at a time: a second waits for the first, so a put
// its caller sent again, the first still being written, finds its notes
// written and writes nothing. A note begun is written whole, its caller
// gone or not; the notes after it are left once the caller is gone.
func (w *Writer) PutFacts(ctx context.Context, project string, notes []spec.FactNote, sweeps []spec.FactSweep) (spec.FactRound, error) {
	if project == "" {
		return spec.FactRound{}, errNoProject
	}
	for _, n := range notes {
		if err := n.ID.Validate(); err != nil {
			return spec.FactRound{}, fmt.Errorf("%w: %s: %w", spec.ErrRefusedRow, n.Path, err)
		}
	}
	// A round is several transactions, so one message's row can't stand for
	// it. Sent again it is made again: a note held as far writes nothing and
	// answers as written, and a sweep finds its sources gone.
	ctx = spec.WithSentWrite(ctx, spec.SentWrite{})
	select {
	case w.intake <- struct{}{}:
	case <-ctx.Done():
		return spec.FactRound{}, ctx.Err()
	}
	defer func() { <-w.intake }()
	if len(sweeps) > 0 {
		if err := w.queueIntake(ctx, func(ctx context.Context, tx *sql.Tx) error {
			for _, s := range sweeps {
				if err := sweep(ctx, tx, s); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			return spec.FactRound{}, err
		}
	}
	var round spec.FactRound
	for _, n := range notes {
		if err := ctx.Err(); err != nil {
			return spec.FactRound{}, err
		}
		at, err := w.advance(ctx, n)
		switch {
		case errors.Is(err, errBehind):
			round.Refused = append(round.Refused, spec.FactRefused{ID: n.ID, At: at})
		case err != nil:
			return spec.FactRound{}, fmt.Errorf("the facts of %s: %w", n.Path, err)
		default:
			round.Written = append(round.Written, n.ID)
		}
	}
	return round, nil
}

// errBehind is a note from past where the record holds its file: what lies
// between was never written.
var errBehind = errors.New("a note starts past where the record holds its file")

// intakeStmts is the most of a note's statements one job of the intake
// runs: one statement of batchRows rows, so a request waits behind no more
// than that.
const intakeStmts = 1

// advance moves n's file from where the record holds it to n.To, writing
// its facts and its checkpoint, and is where the record held it. A note
// the record holds as far is nothing to write. Its rows go in jobs of
// intakeStmts statements, and the file moves, with its checkpoint, in the
// last: a note cut short leaves its file where it was, read again whole,
// and its rows written again are the rows they were.
func (w *Writer) advance(ctx context.Context, n spec.FactNote) (int64, error) {
	ctx = context.WithoutCancel(ctx) // a note begun is written whole
	now := time.Now().UTC()
	var src heldSource
	if err := w.queueIntake(ctx, func(ctx context.Context, tx *sql.Tx) (err error) {
		src, err = source(ctx, tx, n, now)
		return err
	}); err != nil {
		return 0, err
	}
	switch {
	case n.From > src.offset:
		return src.offset, errBehind
	case src.offset >= n.To && src.offset > 0:
		return src.offset, nil
	}
	ss, err := factStmts(n.Facts, src.id, n.ID.Machine)
	if err != nil {
		return src.offset, err
	}
	for len(ss) > intakeStmts {
		part := ss[:intakeStmts]
		ss = ss[intakeStmts:]
		if err := w.queueIntake(ctx, func(ctx context.Context, tx *sql.Tx) error { return execStmts(ctx, tx, part) }); err != nil {
			return src.offset, err
		}
	}
	return src.offset, w.queueIntake(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE sources SET "offset" = ?, size = ?, last_read_at = ? WHERE id = ?`,
			n.To, n.ID.Size, now, src.id); err != nil {
			return err
		}
		if err := execStmts(ctx, tx, ss); err != nil {
			return err
		}
		return checkpoint(ctx, tx, src.id, n)
	})
}

// source is the live source row of n's file, made where there is none: a
// row of another file under the same inode, its head not this file's, is
// gone, and a new one is made.
func source(ctx context.Context, tx *sql.Tx, n spec.FactNote, now time.Time) (heldSource, error) {
	id := n.ID
	var src heldSource
	err := tx.QueryRowContext(ctx, `SELECT id, "offset", head_len, head_sum FROM sources
		WHERE machine = ? AND dev = ? AND ino = ? AND gone_at IS NULL`,
		id.Machine, int64(id.Dev), int64(id.Ino)).Scan(&src.id, &src.offset, &src.headLen, &src.headSum) //nolint:gosec // as in FactsHeld
	switch {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return heldSource{}, err
	case !id.Matches(src.headLen, src.headSum):
		if err := retire(ctx, tx, src.id, now); err != nil {
			return heldSource{}, err
		}
	default:
		head, sum := src.headLen, src.headSum
		if head < transcriptfact.HeadMax { // a head kept short grows with its file
			head, sum = id.HeadLen, headSum(id)
		}
		_, err := tx.ExecContext(ctx, `UPDATE sources SET path = ?, last_read_at = ?, head_len = ?, head_sum = ? WHERE id = ?`,
			n.Path, now, head, sum, src.id)
		return src, err
	}
	src = heldSource{headLen: id.HeadLen, headSum: headSum(id)}
	err = tx.QueryRowContext(ctx, `INSERT INTO sources (machine, kind, dev, ino, head_len, head_sum, path, first_read_at, last_read_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?) RETURNING id`,
		id.Machine, kindOf(id), int64(id.Dev), int64(id.Ino), id.HeadLen, src.headSum, n.Path, now, now).Scan(&src.id) //nolint:gosec // as in FactsHeld
	return src, err
}

// hookSource is the id of the source row of d's machine's hook decisions,
// made where there is none.
func hookSource(ctx context.Context, tx *sql.Tx, d spec.Decision) (id int64, err error) {
	err = tx.QueryRowContext(ctx, hookSourceRead, d.Machine, sourceHook).Scan(&id)
	if !errors.Is(err, sql.ErrNoRows) {
		return id, err
	}
	err = tx.QueryRowContext(ctx, `INSERT INTO sources (machine, kind, first_read_at, last_read_at) VALUES (?, ?, ?, ?) RETURNING id`,
		d.Machine, sourceHook, d.Asked.UTC(), d.Asked.UTC()).Scan(&id)
	return id, err
}

// checkpoint keeps the parser's state at n.To, written only when it
// changed. None, or one over stateMax, drops the one kept, so the file is
// read again from its start.
func checkpoint(ctx context.Context, tx *sql.Tx, source int64, n spec.FactNote) error {
	if n.State == nil || len(n.State) > stateMax {
		_, err := tx.ExecContext(ctx, `DELETE FROM checkpoints WHERE source_id = ?`, source)
		return err
	}
	sum := sha256.Sum256(n.State)
	_, err := tx.ExecContext(ctx, `INSERT INTO checkpoints (source_id, format, state, state_sum) VALUES (?, ?, ?, ?)
		ON CONFLICT (source_id) DO UPDATE SET format = excluded.format, state = excluded.state, state_sum = excluded.state_sum`,
		source, n.Format, n.State, sum[:])
	return err
}

// sweep marks gone each live source of s's machine under its folders that
// is not in s.Seen and was last read before s.At, and drops its
// checkpoint; its facts stay.
func sweep(ctx context.Context, tx *sql.Tx, s spec.FactSweep) error {
	keep := map[[2]uint64]bool{}
	for _, id := range s.Seen {
		keep[[2]uint64{id.Dev, id.Ino}] = true
	}
	rows, err := tx.QueryContext(ctx, `SELECT id, dev, ino, path, last_read_at FROM sources
		WHERE machine = ? AND gone_at IS NULL AND ino IS NOT NULL`, s.Machine) // a source with no inode is no file: a machine's hook decisions
	if err != nil {
		return err
	}
	var gone []int64
	for rows.Next() {
		var id, dev, ino int64
		var path sql.NullString
		var read time.Time
		if err := rows.Scan(&id, &dev, &ino, &path, &read); err != nil {
			return errors.Join(err, rows.Close())
		}
		if !keep[[2]uint64{uint64(dev), uint64(ino)}] && within(path.String, s.Under) && read.Before(s.At) { //nolint:gosec // stored from uint64
			gone = append(gone, id)
		}
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, id := range gone {
		if err := retire(ctx, tx, id, s.At); err != nil {
			return err
		}
	}
	return nil
}

// retire marks the source gone at at and drops its checkpoint.
func retire(ctx context.Context, tx *sql.Tx, source int64, at time.Time) error {
	if _, err := tx.ExecContext(ctx, `UPDATE sources SET gone_at = ? WHERE id = ? AND gone_at IS NULL`, at.UTC(), source); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM checkpoints WHERE source_id = ?`, source)
	return err
}

// dropCheckpoints drops the checkpoint of each source gone, or not read
// since cutoff, and says how many went.
func dropCheckpoints(ctx context.Context, tx *sql.Tx, cutoff time.Time) (int64, error) {
	return affected(tx.ExecContext(ctx, `DELETE FROM checkpoints WHERE source_id IN
		(SELECT id FROM sources WHERE gone_at IS NOT NULL OR last_read_at < $1)`, cutoff))
}

// within is whether path is under one of folders, each compared as the
// system writes it: a path is stored as its feeder wrote it.
func within(path string, folders []string) bool {
	if path == "" {
		return false // a source with no path is under no folder
	}
	path = filepath.Clean(path)
	for _, f := range folders {
		f = filepath.Clean(f)
		if path == f || strings.HasPrefix(path, f+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// headSum is id's head digest in a slice of its own: one into id is
// memory beside id's head, and the driver, handed it through cgo, never
// returns from the statement.
func headSum(id transcriptfact.FileID) []byte { return append([]byte(nil), id.HeadSum[:]...) }

// kindOf is id's source kind, a transcript where it names none.
func kindOf(id transcriptfact.FileID) string {
	if id.Kind == "" {
		return transcriptfact.SourceTranscript
	}
	return id.Kind
}
