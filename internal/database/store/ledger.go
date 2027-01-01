//go:build cgo

package store

// A fleet's ledger as rows of its database: each line a row of the record's
// ledger, one chain per machine in each database, so two fleets on one
// machine keep two chains. A line comes sealed (payload_digest, prev_hash
// and hash made by the ledger's Seal) and is taken only as the next link of
// its machine's chain here: its seq one past the head's, its prev_hash the
// head's hash, or the genesis hash for the first, and its two hashes the
// ones its payload and prev_hash make. Its payload, the line without the
// three hashes in canonical JSON, is kept once in content under its
// digest, so the rows give the lines back whole, for the chain check to
// read as it reads the file.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// ErrRefusedLine is a ledger line Append does not take as given: not one
// JSON object, hashes its payload and prev_hash do not make, or not the
// next link of its machine's chain.
var ErrRefusedLine = errors.New("the ledger refuses the line as given")

// genesis is the prev_hash of a machine's first line: 32 zero bytes, as the
// ledger's Genesis.
const genesis = "0000000000000000000000000000000000000000000000000000000000000000"

// The chain's keys on a line, which its payload leaves out.
const (
	keyDigest = "payload_digest"
	keyPrev   = "prev_hash"
	keyHash   = "hash"
)

// The line's members the ledger row holds in a column of the same name.
const (
	memberMachine = "machine"
	memberSeq     = "seq"
	memberAt      = "at"
	memberAction  = "action"
	memberClass   = "class"
	// classFull is the class of a line that names none, the column's default.
	classFull = "full"
)

// ledgerText are the line's text members the ledger row keeps, each with
// its column, in the order LedgerLines reads them; "" on the line is NULL
// in the row. config is the line's name for config_version_id.
func ledgerText() [textColumns]struct{ member, column string } {
	return [textColumns]struct{ member, column string }{
		{"project", "project"}, {"agent", "agent"}, {"run_id", "run_id"}, {"reason", "reason"},
		{"by", "by"}, {"config", "config_version_id"}, {"region", "region"}, {"tenant", "tenant"},
	}
}

// textColumns is how many text members the ledger row keeps, and textAgent
// the place of the line's agent among them.
const (
	textColumns = 8
	textAgent   = 1
)

// A sealedLine is a ledger line as Append reads it: its payload in
// canonical form, its three hashes, and what its row's columns hold.
type sealedLine struct {
	payload            []byte
	digest, prev, hash string
	row                ledgerRow
}

// readSealed reads line, one JSON object with no name twice, into its
// payload, its hashes and its row.
func readSealed(line []byte) (sealedLine, error) {
	var l sealedLine
	members := map[string]jsontext.Value{}
	if !jsontext.Value(line).IsValid() || json.Unmarshal(line, &members) != nil {
		return l, fmt.Errorf("%w: a ledger line is one JSON object, no name twice", ErrRefusedLine)
	}
	for k, h := range map[string]*string{keyDigest: &l.digest, keyPrev: &l.prev, keyHash: &l.hash} {
		if err := json.Unmarshal(members[k], h); err != nil {
			return l, fmt.Errorf("%w: a ledger line's %s is no string", ErrRefusedLine, k)
		}
		delete(members, k)
	}
	p, err := json.Marshal(members)
	if err != nil {
		return l, fmt.Errorf("%w: a ledger line's payload: %w", ErrRefusedLine, err)
	}
	payload := jsontext.Value(p)
	if err := payload.Canonicalize(); err != nil {
		return l, fmt.Errorf("%w: a ledger line's payload: %w", ErrRefusedLine, err)
	}
	l.payload = payload
	l.row, err = rowOf(members)
	return l, err
}

// rowOf is what the ledger row's columns hold of a line's members.
func rowOf(members map[string]jsontext.Value) (ledgerRow, error) {
	r := ledgerRow{class: classFull}
	if json.Unmarshal(members[memberSeq], &r.seq) != nil || r.seq == 0 {
		return r, fmt.Errorf("%w: a ledger line's seq is no whole number from 1", ErrRefusedLine)
	}
	if json.Unmarshal(members[memberAt], &r.at) != nil {
		return r, fmt.Errorf("%w: a ledger line's at is no time", ErrRefusedLine)
	}
	texts := map[string]*string{memberMachine: &r.machine, memberAction: &r.action, memberClass: &r.class}
	for i, c := range ledgerText() {
		texts[c.member] = &r.text[i].String
	}
	for k, to := range texts {
		if v, ok := members[k]; ok && json.Unmarshal(v, to) != nil {
			return r, fmt.Errorf("%w: a ledger line's %s is no string", ErrRefusedLine, k)
		}
	}
	for i := range r.text {
		r.text[i].Valid = r.text[i].String != ""
	}
	if r.machine == "" || r.action == "" {
		return r, fmt.Errorf("%w: a ledger line names no machine or no action", ErrRefusedLine)
	}
	return r, nil
}

// links checks l's own hashes: payload_digest is sha256 of its payload, and
// hash is sha256 of prev_hash's bytes and then the digest's.
func (l sealedLine) links() error {
	prev, err := hex.DecodeString(l.prev)
	if err != nil || len(prev) != sha256.Size || l.prev != hex.EncodeToString(prev) {
		return fmt.Errorf("%w: a ledger line's prev_hash %q is not 32 bytes of lowercase hex", ErrRefusedLine, l.prev)
	}
	digest, hash := sealOnto(prev, l.payload)
	if l.digest != digest {
		return fmt.Errorf("%w: a ledger line's payload_digest is not its payload's sha256", ErrRefusedLine)
	}
	if l.hash != hash {
		return fmt.Errorf("%w: a ledger line's hash is not sha256 of its prev_hash and payload_digest", ErrRefusedLine)
	}
	return nil
}

// appendWrite is Append's write: line taken as the next link of its
// machine's chain in this database, its row and its payload, and head set
// to where it went.
func appendWrite(line []byte, head *spec.Head) write {
	return func(ctx context.Context, tx *sql.Tx) error {
		l, err := readSealed(line)
		if err != nil {
			return err
		}
		if err := l.links(); err != nil {
			return err
		}
		r := l.row
		was, err := headOf(ctx, tx, r.machine)
		if err != nil {
			return err
		}
		if want := chainedOnto(was); r.seq != was.Seq+1 || l.prev != want {
			return fmt.Errorf("%w: %s's ledger line %d onto %.12s is not the next link: the head is %d at %.12s",
				ErrRefusedLine, r.machine, r.seq, l.prev, was.Seq, want)
		}
		if err := putRow(ctx, tx, l); err != nil {
			return err
		}
		*head = spec.Head{Seq: r.seq, Hash: l.hash}
		return nil
	}
}

// ledgerInsert is a ledger line's row, hot (hot.go): every decision a hook
// records writes one.
var (
	ledgerInsert = hot(ledgerRowText())                                                                                              //nolint:gochecknoglobals // a statement's text, hot (hot.go)
	headRead     = hot(`SELECT seq, hash FROM ledger WHERE machine = $1 AND seq = (SELECT max(seq) FROM ledger WHERE machine = $1)`) //nolint:gochecknoglobals // a statement's text, hot (hot.go)
)

// ledgerRowText is the insert of a ledger row: the columns putRow's values
// follow in order.
func ledgerRowText() string {
	cols := []string{memberMachine, memberSeq, memberAt, memberAction, memberClass, keyDigest, keyPrev, keyHash}
	for _, c := range ledgerText() {
		cols = append(cols, c.column)
	}
	return `INSERT INTO ledger ("` + strings.Join(cols, `", "`) + `") VALUES (` + strings.Repeat("?, ", len(cols)-1) + `?)`
}

// putRow writes l's payload and its ledger row.
func putRow(ctx context.Context, tx *sql.Tx, l sealedLine) error {
	r := l.row
	if err := putLineContent(ctx, tx, l.digest, l.payload); err != nil {
		return fmt.Errorf("keep ledger line %d's payload: %w", r.seq, err)
	}
	vals := []any{r.machine, r.seq, r.at.UTC(), r.action, r.class, unhex(l.digest), unhex(l.prev), unhex(l.hash)}
	for i := range textColumns {
		vals = append(vals, r.text[i])
	}
	if _, err := tx.ExecContext(ctx, ledgerInsert, vals...); err != nil {
		return fmt.Errorf("put %s's ledger line %d: %w", r.machine, r.seq, err)
	}
	mark(ctx, spec.Moved{Table: spec.MovedLedger, Agent: r.text[textAgent].String, What: r.action, Machine: r.machine, Line: r.seq})
	return nil
}

// headOf is the last link of machine's chain in the database q reads, the
// zero Head where it has none.
func headOf(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, machine string,
) (spec.Head, error) {
	var h spec.Head
	var hash []byte
	err := q.QueryRowContext(ctx, headRead, machine).Scan(&h.Seq, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		return spec.Head{}, nil
	}
	if err != nil {
		return spec.Head{}, fmt.Errorf("read %s's ledger head: %w", machine, err)
	}
	h.Hash = hex.EncodeToString(hash)
	return h, nil
}

// chainedOnto is the prev_hash of the line after h: h's hash, or genesis
// after none.
func chainedOnto(h spec.Head) string {
	if h.Seq == 0 {
		return genesis
	}
	return h.Hash
}

// unhex is s's bytes; s is lowercase hex, as links has checked.
func unhex(s string) []byte {
	b, _ := hex.DecodeString(s) //nolint:errcheck // links checked s is hex
	return b
}

// LedgerLines writes machine's chain in this database to w, every
// machine's where machine is "", a line a row in machine and then seq
// order, as the file holds them: each row's payload as kept, with the
// row's own columns over the members they hold, and the row's three hashes.
// A row changed after it was written, in a column or in its payload, gives
// a line whose hashes no longer hold, so the chain check that reads the
// file (the ledger's Verify) names that row.
func (s *Store) LedgerLines(ctx context.Context, machine string, w io.Writer) error {
	return s.LedgerAfter(ctx, machine, 0, w)
}

// LedgerAfter is LedgerLines from past seq after of each chain it writes,
// so a reader of one machine's chain asks only for the links it has not.
// It reads the ledger's rows alone first, up to fewLines of them: an ask
// past the newest line, a round's usual ask, reads no payload and joins
// nothing, and a few lines take their payloads by digest (payloadsOf), by
// content's key. A longer tail, a reader's first read, takes them in one
// join as it streams (joinedAfter), which costs less a line.
func (s *Store) LedgerAfter(ctx context.Context, machine string, after uint64, w io.Writer) error {
	rows, err := s.ledgerRows(ctx, machine, after, fewLines+1)
	if err != nil {
		return err
	}
	if len(rows) > fewLines {
		return s.joinedAfter(ctx, machine, after, w)
	}
	return s.writeLines(ctx, rows, w)
}

// fewLines is the most lines past a seq whose payloads are read by digest;
// a tail longer than it is read in one join. A round asks for the lines
// written since its last, a handful; on the gate's fixture, digest lookups
// cost more a line than the join from some hundreds of lines.
const fewLines = 64

// joinedBatch is the most lines one joined query reads.
const joinedBatch = 1000

// ledgerRows is up to limit of the ledger's rows past seq after, machine's
// or every machine's, in machine and seq order, without their payloads.
func (s *Store) ledgerRows(ctx context.Context, machine string, after uint64, limit int) (_ []ledgerRow, err error) {
	q := `SELECT seq, machine, "at", action, class, payload_digest, prev_hash, hash, ` + strings.Join(textColumnsOf(""), ", ") + //nolint:gosec // column names from this file; the machine bound
		` FROM ledger WHERE (? = '' OR machine = ?) AND seq > ? QUALIFY row_number() OVER (ORDER BY machine, seq) <= ? ORDER BY machine, seq`
	rs, err := s.db.QueryContext(ctx, q, machine, machine, after, limit)
	if err != nil {
		return nil, fmt.Errorf("read %s's ledger: %w", machine, err)
	}
	defer func() { err = errors.Join(err, rs.Close()) }()
	var rows []ledgerRow
	for rs.Next() {
		var r ledgerRow
		to := []any{&r.seq, &r.machine, &r.at, &r.action, &r.class, &r.digest, &r.prev, &r.hash}
		for i := range r.text {
			to = append(to, &r.text[i])
		}
		if err := rs.Scan(to...); err != nil {
			return nil, fmt.Errorf("read a row of %s's ledger: %w", machine, err)
		}
		rows = append(rows, r)
	}
	return rows, rs.Err()
}

// LedgerPicked writes machine's lines of pick, as LedgerAfter writes them,
// and with them those no reader can read (unreadableRow), so a reader counts
// them (R5): with a time, every one at that time or after; with actions and
// no time, those whose action column is one asked for. A line's time is kept
// to the microsecond, so the time asked is a microsecond early: the reader
// picks again. No payload of a row outside the time is read, nor, with no
// time, of a row of another action.
func (s *Store) LedgerPicked(ctx context.Context, machine string, pick spec.LedgerPick, w io.Writer) error {
	return s.joined(ctx, machine, 0, filterOf(pick), w)
}

// filterOf is pick as the rows a read goes through and those of them it
// keeps.
func filterOf(pick spec.LedgerPick) rowFilter {
	var actions string
	var args []any
	if len(pick.Actions) > 0 {
		actions = `action IN (` + strings.TrimSuffix(strings.Repeat("?, ", len(pick.Actions)), ", ") + `)`
		for _, a := range pick.Actions {
			args = append(args, a)
		}
	}
	if pick.Since.IsZero() {
		if actions == "" {
			return rowFilter{}
		}
		return rowFilter{rows: ` AND ` + actions, rowArgs: args}
	}
	f := rowFilter{rows: ` AND "at" >= ?`, rowArgs: []any{pick.Since.UTC().Truncate(time.Microsecond).Add(-time.Microsecond)}}
	if actions != "" {
		f.keep, f.keepArgs = `l.`+actions+` OR `+unreadableRow, args
	}
	return f
}

// unreadableRow is SQL true of a joined row that a reader may not read as a
// line: no payload, one that is not its digest's, or one of no schema this
// release reads. A filtered read keeps these too, so its reader counts them
// as a whole read does (R5); a readable one among them it leaves out again.
const unreadableRow = `CASE WHEN c.bytes IS NULL OR sha256(c.bytes) <> lower(hex(l.payload_digest)) THEN true` +
	` ELSE NOT regexp_matches(decode(c.bytes), '"schema":[12][,}]') END`

// A rowFilter narrows a read of the ledger's rows, in SQL of placeholders
// alone, and their values: rows, after a WHERE of the ledger's own columns,
// is the rows gone through, and no other row's payload is read; keep, of a
// row l joined to its payload c, is those of them written, "" every one.
type rowFilter struct {
	rows, keep        string
	rowArgs, keepArgs []any
}

// joinedAfter is LedgerAfter's lines with their payloads joined to them,
// written as they come, machine by machine in seq ranges of joinedBatch: one
// query over a whole ledger sorted every payload at once, which the memory
// bound refused. The last seq of each machine is taken first, so lines
// written meanwhile are not in the answer.
func (s *Store) joinedAfter(ctx context.Context, machine string, after uint64, w io.Writer) error {
	return s.joined(ctx, machine, after, rowFilter{}, w)
}

// joined is joinedAfter of the rows f keeps.
func (s *Store) joined(ctx context.Context, machine string, after uint64, f rowFilter, w io.Writer) error {
	defer s.hot.whole()()
	ends, err := s.ledgerEnds(ctx, machine, after, f)
	if err != nil {
		return err
	}
	for _, e := range ends {
		for lo := e.after; lo < e.seq; lo += joinedBatch {
			if err := s.joinedRange(ctx, e.machine, lo, min(lo+joinedBatch, e.seq), f, w); err != nil {
				return err
			}
		}
	}
	return nil
}

// A ledgerEnd is the seqs of a machine a read goes through: past after, up
// to seq.
type ledgerEnd struct {
	machine    string
	after, seq uint64
}

// ledgerEnds is, of each machine with a row of f past seq after, machine's
// alone where it names one, the seqs from its first such row to its last, in
// machine order. Rows are not always appended in time order, so a row
// between them may be outside f.
func (s *Store) ledgerEnds(ctx context.Context, machine string, after uint64, f rowFilter) (_ []ledgerEnd, err error) {
	q := `SELECT machine, min(seq), max(seq) FROM ledger WHERE (? = '' OR machine = ?) AND seq > ?` + f.rows + ` GROUP BY machine ORDER BY machine` //nolint:gosec // column names from this file; the values bound
	rs, err := s.db.QueryContext(ctx, q, append([]any{machine, machine, after}, f.rowArgs...)...)
	if err != nil {
		return nil, fmt.Errorf("read %s's ledger: %w", machine, err)
	}
	defer func() { err = errors.Join(err, rs.Close()) }()
	var ends []ledgerEnd
	for rs.Next() {
		var e ledgerEnd
		if err := rs.Scan(&e.machine, &e.after, &e.seq); err != nil {
			return nil, fmt.Errorf("read the end of %s's ledger: %w", machine, err)
		}
		e.after-- // the first row is past the one before it
		ends = append(ends, e)
	}
	return ends, rs.Err()
}

// joinedRange writes machine's lines past seq lo up to hi. The join is to the
// content its lines name alone: content holds every event's payload too, and
// a join to all of it built its hash table of every payload, the database's
// size in memory, which a bound below it refused.
func (s *Store) joinedRange(ctx context.Context, machine string, lo, hi uint64, f rowFilter, w io.Writer) (err error) {
	keep := ""
	if f.keep != "" {
		keep = ` WHERE ` + f.keep
	}
	q := `WITH l AS (SELECT * FROM ledger WHERE machine = ? AND seq > ? AND seq <= ?` + f.rows + `)` + //nolint:gosec // column names from this file; the values bound
		` SELECT l.seq, l.machine, l.at, l.action, l.class, l.payload_digest, l.prev_hash, l.hash, c.bytes, ` + strings.Join(textColumnsOf("l."), ", ") +
		` FROM l LEFT JOIN (SELECT digest, bytes FROM content WHERE digest IN (SELECT lower(hex(payload_digest)) FROM l)) c` +
		` ON c.digest = lower(hex(l.payload_digest))` + keep + ` ORDER BY l.seq`
	rs, err := s.db.QueryContext(ctx, q, slices.Concat([]any{machine, lo, hi}, f.rowArgs, f.keepArgs)...)
	if err != nil {
		return fmt.Errorf("read %s's ledger: %w", machine, err)
	}
	defer func() { err = errors.Join(err, rs.Close()) }()
	for rs.Next() {
		var r ledgerRow
		to := []any{&r.seq, &r.machine, &r.at, &r.action, &r.class, &r.digest, &r.prev, &r.hash, &r.payload}
		for i := range r.text {
			to = append(to, &r.text[i])
		}
		if err := rs.Scan(to...); err != nil {
			return fmt.Errorf("read a row of %s's ledger: %w", machine, err)
		}
		if err := writeLine(w, r); err != nil {
			return err
		}
	}
	return rs.Err()
}

// textColumnsOf is the ledger's text columns, quoted, each after prefix.
func textColumnsOf(prefix string) []string {
	out := make([]string, 0, textColumns)
	for _, c := range ledgerText() {
		out = append(out, prefix+`"`+c.column+`"`)
	}
	return out
}

// held is l as LedgerAfter writes it once it is stored: its row's time is the
// microsecond the column keeps.
func (l sealedLine) held() ([]byte, error) {
	r := l.row
	r.at = r.at.UTC().Truncate(time.Microsecond)
	r.payload, r.digest, r.prev, r.hash = l.payload, unhex(l.digest), unhex(l.prev), unhex(l.hash)
	var b bytes.Buffer
	err := writeLine(&b, r)
	return b.Bytes(), err
}

// writeLine writes r to w as a line of the file.
func writeLine(w io.Writer, r ledgerRow) error {
	line, err := r.line()
	if err != nil {
		return err
	}
	_, err = w.Write(append(line, '\n'))
	return err
}

// writeLines writes rows to w as lines of the file, each with its payload
// as content keeps it (payloadsOf); none asks nothing.
func (s *Store) writeLines(ctx context.Context, rows []ledgerRow, w io.Writer) error {
	if len(rows) == 0 {
		return nil
	}
	kept, err := s.payloadsOf(ctx, rows)
	if err != nil {
		return err
	}
	for _, r := range rows {
		r.payload = kept[hex.EncodeToString(r.digest)]
		if err := writeLine(w, r); err != nil {
			return err
		}
	}
	return nil
}

// payloadsOf is the payload content keeps for each of rows' digests, by
// the digest as content keys it, lowercase hex; a digest content does not
// hold is not in it, so its line is its columns alone, as a LEFT JOIN gave.
func (s *Store) payloadsOf(ctx context.Context, rows []ledgerRow) (_ map[string][]byte, err error) {
	digests := make([]any, 0, len(rows))
	seen := make(map[string]bool, len(rows))
	for _, r := range rows {
		if d := hex.EncodeToString(r.digest); len(r.digest) > 0 && !seen[d] {
			seen[d] = true
			digests = append(digests, d)
		}
	}
	kept := make(map[string][]byte, len(digests))
	if len(digests) == 0 {
		return kept, nil
	}
	q := `SELECT digest, bytes FROM content WHERE digest IN (` + strings.TrimSuffix(strings.Repeat("?, ", len(digests)), ", ") + `)` //nolint:gosec // placeholders only; the digests bound
	rs, err := s.db.QueryContext(ctx, q, digests...)
	if err != nil {
		return nil, fmt.Errorf("read the ledger's payloads: %w", err)
	}
	defer func() { err = errors.Join(err, rs.Close()) }()
	for rs.Next() {
		var d string
		var b []byte
		if err := rs.Scan(&d, &b); err != nil {
			return nil, fmt.Errorf("read a ledger payload: %w", err)
		}
		kept[d] = b
	}
	return kept, rs.Err()
}

// A ledgerRow is one row of the ledger and the payload kept for it.
type ledgerRow struct {
	seq                    uint64
	machine, action, class string
	at                     time.Time
	text                   [textColumns]sql.NullString
	digest, prev, hash     []byte
	payload                []byte
}

// line is r as a line of the file: its payload's members, each the row's
// own value where the row holds one, and its three hashes, so a column
// changed since gives a payload its digest is not. A payload that is
// itself no longer the one its digest names is given as kept, the row's
// columns not laid over it, so the check names that row too. A row whose
// payload is not kept is its columns alone, which no digest holds.
func (r ledgerRow) line() ([]byte, error) {
	m := map[string]jsontext.Value{}
	if len(r.payload) > 0 && json.Unmarshal(r.payload, &m) != nil {
		return nil, fmt.Errorf("ledger line %d's kept payload is no JSON object", r.seq)
	}
	if sum := sha256.Sum256(r.payload); len(r.payload) == 0 || bytes.Equal(sum[:], r.digest) {
		if err := r.over(m); err != nil {
			return nil, err
		}
	}
	for k, h := range map[string][]byte{keyDigest: r.digest, keyPrev: r.prev, keyHash: r.hash} {
		m[k] = jsontext.Value(`"` + hex.EncodeToString(h) + `"`)
	}
	return json.Marshal(m)
}

// over lays r's columns over m, a line's members: each column's value where
// it is not the member's; a NULL text column takes its member away, unless
// the member is "", which a NULL holds. at
// stays the member's where it is the column's to the microsecond the column
// keeps, and class stays unnamed where it is the default.
func (r ledgerRow) over(m map[string]jsontext.Value) error {
	set := map[string]any{memberSeq: r.seq, memberMachine: r.machine, memberAction: r.action}
	for i, c := range ledgerText() {
		var was string
		switch {
		case r.text[i].Valid:
			set[c.member] = r.text[i].String
		case json.Unmarshal(m[c.member], &was) != nil || was != "":
			delete(m, c.member)
		}
	}
	var at time.Time
	if json.Unmarshal(m[memberAt], &at) != nil || !at.Truncate(time.Microsecond).Equal(r.at) {
		set[memberAt] = r.at.UTC()
	}
	class := classFull
	if v, ok := m[memberClass]; ok && json.Unmarshal(v, &class) != nil {
		class = ""
	}
	if class != r.class {
		set[memberClass] = r.class
	}
	for k, x := range set {
		v, err := json.Marshal(x)
		if err != nil {
			return fmt.Errorf("ledger line %d's %s: %w", r.seq, k, err)
		}
		m[k] = v
	}
	return nil
}
