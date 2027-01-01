//go:build cgo

package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/agentmarks"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// maxFields is the most bytes an event's data holds in its row, as the
// record's check of events.fields has it.
const maxFields = 8 << 10

// maxPayload is the most bytes one payload holds, as the record's check of
// content.bytes has it.
const maxPayload = 64 << 20

// PutEvent writes e as one row of the fleet's events, found by its id: the
// same event put again changes nothing, so a writer that could not tell
// whether a put committed may send it again. An event with no id, time,
// project, kind or source, or with more data than a row holds, is refused
// before the transaction, as spec.ErrRefusedRow. A key e left unread is NULL, never "" or 0.
//
// An event whose data is too large for its row names it by its sha256,
// e.DataBlob, and payload is that data: it is put as the row of content
// found by its digest, in the same transaction as the event, so neither is
// there without the other, and the same payload from two events is one row.
// payload is nil when e.DataBlob is empty. A payload whose sha256 is not
// e.DataBlob, or whose size is not e.DataBytes, is refused before the
// transaction, and so is a digest with no payload or a payload with none.
func (w *Writer) PutEvent(ctx context.Context, e spec.SpoolEvent, payload []byte) error {
	return w.putEvent(ctx, w.in, w.requests, e, payload)
}

// PutEventLater is PutEvent below every request: the event is a job of the
// intake (queueIntake), so a request never waits behind it, and it waits for
// as long as requests do. It is for an event no answer depends on. One that
// moves its agent's state goes in as a request all the same: the agent's
// next move waits for it, and a request may bring that one.
func (w *Writer) PutEventLater(ctx context.Context, e spec.SpoolEvent, payload []byte) error {
	return w.putEvent(ctx, w.low, w.below, e, payload)
}

// putEvent is PutEvent, queued on q where e moves no agent's state.
func (w *Writer) putEvent(ctx context.Context, q chan job, l *lane, e spec.SpoolEvent, payload []byte) error {
	wr, err := eventWrite(e, payload)
	if err != nil {
		return err
	}
	return w.putMoving(ctx, q, l, e, w.keepingHooks(wr, e))
}

// putMoving queues wr, the write of e, with the row of e's agent where e
// moves its state, and on q where it moves none.
func (w *Writer) putMoving(ctx context.Context, q chan job, l *lane, e spec.SpoolEvent, wr write) error {
	m, ok := agentmarks.OfEvent(e)
	if !ok {
		return w.queueOn(ctx, q, l, eventsTable, wr)
	}
	return w.changing(ctx, []agentMove{{project: e.Project, agent: e.Agent, mark: m}}, func(states []spec.AgentStateChange, told func(error)) error {
		return w.queueTold(ctx, eventsTable, changingStates(states, wr), told)
	})
}

// checkEvent is e's data fields, or why PutEvent refuses e and its payload
// before the transaction.
func checkEvent(e spec.SpoolEvent, payload []byte) (sql.NullString, error) {
	if e.Project == "" {
		return sql.NullString{}, errNoProject
	}
	fields, err := eventFields(e)
	if err == nil {
		err = checkPayload(e, payload)
	}
	switch {
	case errors.Is(err, spec.ErrRefusedRow):
		return fields, err
	case err != nil:
		return fields, fmt.Errorf("%w: %w", spec.ErrRefusedRow, err)
	}
	return fields, nil
}

// eventWrite is the write of e and its payload, stamped where e is to be
// (StampEvent), or why PutEvent refuses them before the transaction.
func eventWrite(e spec.SpoolEvent, payload []byte) (write, error) {
	if e.ToStamp() {
		return stampWrite(spec.EventToStamp{Event: e, Payload: payload})
	}
	fields, err := checkEvent(e, payload)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, tx *sql.Tx) error {
		return putEventRow(ctx, tx, e, fields, payload)
	}, nil
}

// putEventRow puts e's row in tx, its data fields, and the content it names,
// and marks what it moved.
func putEventRow(ctx context.Context, tx *sql.Tx, e spec.SpoolEvent, fields sql.NullString, payload []byte) error {
	if len(payload) > 0 {
		if err := putContent(ctx, tx, e.DataBlob, payload); err != nil {
			return fmt.Errorf("put the content %s of the event %s: %w", e.DataBlob, e.ID, err)
		}
	}
	if err := insertEvent(ctx, tx, e, fields); err != nil {
		return err
	}
	m := spec.Moved{Table: eventsTable, Agent: e.Agent, What: e.Kind, At: e.TS}
	if e.Kind == spec.SpoolSessionStart {
		m.Source = e.Str("source")
	}
	mark(ctx, m)
	return nil
}

// A piece of content is kept once, by its digest: contentHeld asks whether it
// is, and contentRow puts a ledger line's payload that is not, both hot, as
// every decision a hook records puts one.
var (
	contentHeld = hot(`SELECT count(*) FROM content WHERE digest = ?`)     //nolint:gochecknoglobals // a statement's text, hot (hot.go)
	contentRow  = hot(`INSERT INTO content (digest, bytes) VALUES (?, ?)`) //nolint:gochecknoglobals // a statement's text, hot (hot.go)
)

// eventContentRow is contentRow for an event's data. It is not hot: a
// prepared statement keeps the values it last ran with, and an event's
// payload may be maxPayload bytes.
const eventContentRow = `INSERT INTO content (bytes, digest) VALUES (?, ?)`

// putContent keeps payload, an event's data, by its digest. One already held
// is left as it is.
func putContent(ctx context.Context, tx *sql.Tx, digest string, payload []byte) error {
	held, err := holdsContent(ctx, tx, digest)
	if err != nil || held {
		return err
	}
	_, err = tx.ExecContext(ctx, eventContentRow, payload, digest)
	return err
}

// putLineContent is putContent for a ledger line's payload.
func putLineContent(ctx context.Context, tx *sql.Tx, digest string, payload []byte) error {
	held, err := holdsContent(ctx, tx, digest)
	if err != nil || held {
		return err
	}
	_, err = tx.ExecContext(ctx, contentRow, digest, payload)
	return err
}

// holdsContent is whether content holds digest's piece, as tx sees it.
func holdsContent(ctx context.Context, tx *sql.Tx, digest string) (bool, error) {
	var n int
	err := tx.QueryRowContext(ctx, contentHeld, digest).Scan(&n)
	return n > 0, err
}

// dropContent deletes at most contentChunk rows c of content that cond, a
// condition on c, holds, and says how many went.
func dropContent(ctx context.Context, tx *sql.Tx, cond string) (int64, error) {
	return affected(tx.ExecContext(ctx, fmt.Sprintf(`DELETE FROM content WHERE rowid IN (SELECT c.rowid FROM content c WHERE %s LIMIT %d)`,
		cond, contentChunk)))
}

// eraseContent deletes the piece of content digest names.
func eraseContent(ctx context.Context, tx *sql.Tx, digest string) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM content WHERE digest = ?`, digest)
	return err
}

var _ spec.MachineEvents = (*Writer)(nil)

// PutMachineEvents writes events, which no fleet holds, as rows of the
// events with no project, all in one transaction and as few statements as
// the batch takes (factbatch.go), in their order, each found by its id as
// PutEvent's are. One that names a fleet or content, or that PutEvent would
// refuse for another reason, refuses them all as spec.ErrRefusedRow.
func (w *Writer) PutMachineEvents(ctx context.Context, events []spec.SpoolEvent) error {
	rows := newBatch(eventHead, eventTail, eventWidth)
	for _, e := range events {
		if e.Project != "" || e.DataBlob != "" {
			return fmt.Errorf("%w: the event %s names a fleet or content, so it is not the machine's", spec.ErrRefusedRow, e.ID)
		}
		f, err := eventFields(e)
		if err != nil {
			return fmt.Errorf("%w: %w", spec.ErrRefusedRow, err)
		}
		rows.add([]any{e.ID}, eventArgs(e, f)...)
	}
	ss := rows.stmts()
	return w.queueTo(ctx, eventsTable, func(ctx context.Context, tx *sql.Tx) error {
		for _, s := range ss {
			if _, err := tx.ExecContext(ctx, s.q, s.args...); err != nil {
				return fmt.Errorf("put the machine's events: %w", refusedRow(err))
			}
		}
		return nil
	})
}

// An event's row is eventHead, a tuple of eventWidth values (eventArgs) and,
// but for a write's first try (putNew), eventTail: a row whose id is held is
// left as it is. The machine's events go in as one statement of many rows
// (PutMachineEvents).
const (
	eventHead = `INSERT INTO events
		(id, "at", session_id, step_id, run_id, project, agent, kind, native, src, fields,
		config_version_id, machine, cwd, start_id, instance_of, runtime, runtime_version,
		pid, pid_start, data_digest, data_bytes)
		VALUES `
	eventTail  = ` ON CONFLICT (id) DO NOTHING`
	eventWidth = 22
	eventData  = 10 // where among them its data is, fields
)

// eventRow is one event's row, and eventAgain the same leaving a held one as
// it is: hot, as every hook puts some.
var (
	eventRow   = hot(eventHead + eventTuple()) //nolint:gochecknoglobals // a statement's text, hot (hot.go)
	eventAgain = hot(eventRow + eventTail)     //nolint:gochecknoglobals // a statement's text, hot (hot.go)
)

// eventTuple is an event's values, its data given as text: a value for a JSON
// column has the statement planned again each time (hot.go).
func eventTuple() string {
	vals := slices.Repeat([]string{"?"}, eventWidth)
	vals[eventData] = "CAST(? AS VARCHAR)"
	return "(" + strings.Join(vals, ", ") + ")"
}

// insertEvent puts e's row in tx, its data fields. A row with e's id is
// left as it is.
func insertEvent(ctx context.Context, tx *sql.Tx, e spec.SpoolEvent, fields sql.NullString) error {
	_, err := putNew(ctx, tx, eventRow, eventAgain, eventArgs(e, fields)...)
	if err != nil {
		return fmt.Errorf("put the event %s: %w", e.ID, refusedRow(err))
	}
	return nil
}

// eventArgs are e's row's values, in eventHead's order, fields its data.
func eventArgs(e spec.SpoolEvent, fields sql.NullString) []any {
	var runtime, version, pidStart string
	var pid sql.NullInt64
	if e.Runtime != nil {
		runtime, version = e.Runtime.Name, e.Runtime.Version
	}
	if e.Proc != nil {
		pid, pidStart = sql.NullInt64{Int64: int64(e.Proc.PID), Valid: e.Proc.PID > 0}, e.Proc.Start
	}
	size := sql.NullInt64{Int64: int64(e.DataBytes), Valid: e.DataBlob != ""}
	return []any{e.ID, e.TS.UTC(), null(e.Session), null(e.Step), null(e.RunID), null(e.Project), null(e.Agent),
		e.Kind, null(e.Native), e.Src, fields, null(e.ConfigVer), null(e.Machine), null(e.Cwd),
		null(e.StartID), null(e.InstanceOf), null(runtime), null(version), pid, null(pidStart),
		null(e.DataBlob), size}
}

// eventFields is e's data as its row holds it, NULL where it has none, or
// why e is not a row.
func eventFields(e spec.SpoolEvent) (sql.NullString, error) {
	var none sql.NullString
	switch {
	case e.ID == "":
		return none, errors.New("an event has no id")
	case e.TS.IsZero():
		return none, fmt.Errorf("the event %s has no time", e.ID)
	case e.Kind == "" || e.Src == "":
		return none, fmt.Errorf("the event %s names no kind or no source", e.ID)
	case len(e.Data) == 0:
		return none, nil
	}
	b, err := json.Marshal(e.Data)
	if err != nil {
		return none, fmt.Errorf("the data of the event %s: %w", e.ID, err)
	}
	if len(b) > maxFields {
		return none, fmt.Errorf("the data of the event %s is %d bytes, and a row holds %d", e.ID, len(b), maxFields)
	}
	return sql.NullString{String: string(b), Valid: true}, nil
}

// checkPayload is why payload is not the content e names, or nil.
func checkPayload(e spec.SpoolEvent, payload []byte) error {
	switch {
	case e.DataBlob == "" && len(payload) == 0:
		return nil
	case e.DataBlob == "":
		return fmt.Errorf("the event %s brings %d bytes of payload and names no content", e.ID, len(payload))
	case len(payload) == 0:
		return fmt.Errorf("the event %s names the content %s and brings no payload", e.ID, e.DataBlob)
	case len(payload) > maxPayload:
		return fmt.Errorf("the payload of the event %s is %d bytes, and content holds %d", e.ID, len(payload), maxPayload)
	case len(payload) != e.DataBytes:
		return fmt.Errorf("the payload of the event %s is %d bytes, and the event says %d", e.ID, len(payload), e.DataBytes)
	}
	sum := sha256.Sum256(payload)
	if got := hex.EncodeToString(sum[:]); got != e.DataBlob {
		return fmt.Errorf("the payload of the event %s hashes to %s, not the %s it names", e.ID, got, e.DataBlob)
	}
	return nil
}

// dropEvents deletes at most sweepChunk rows e of the events that cond, a
// condition on e and the cut-off $1, holds, and says how many went.
func dropEvents(ctx context.Context, tx *sql.Tx, cond string, cutoff time.Time) (int64, error) {
	return affected(tx.ExecContext(ctx, fmt.Sprintf(`DELETE FROM events WHERE rowid IN (SELECT e.rowid FROM events e WHERE %s LIMIT %d)`,
		cond, sweepChunk), cutoff))
}

// rollUp is the insert of c's rollups of every day before cut-off $1 that has
// none yet: one row a day, kind, adapter, op, target, outcome and reason, its
// count the calls (a sum row's count, else 1), its failures, the latest
// call's time in microseconds, and the median and 99th percentile of a
// call's time, a sum row weighing as one call of its mean. The id names the
// day, the class and the group (rollupID), so the insert is the same row
// however often it runs.
func rollUp(c edgeClass) string {
	return `INSERT INTO events (id, "at", project, kind, src, machine, fields)
SELECT ` + rollupID("day", "'"+c.name+"'", strings.Fields("project kind adapter op target outcome reason")) + `,
	day, project, kind, '` + edgeDaySrc + `', machine,
	json_object('adapter', adapter, 'op', op, 'target', target, 'outcome', outcome, 'reason', reason,
		'day', strftime(day, '%Y-%m-%d'), 'count', calls, 'failures', CASE WHEN outcome = 'ok' THEN 0 ELSE calls END,
		'latest_us', latest_us, 'p50_ns', p50, 'p99_ns', p99)
FROM (
	SELECT ` + edgeDay + ` AS day, e.project, e.kind, any_value(e.machine) AS machine,
		coalesce(e.fields->>'adapter', '') AS adapter, coalesce(e.fields->>'op', '') AS op,
		coalesce(e.fields->>'target', '') AS target, coalesce(e.fields->>'outcome', '') AS outcome,
		coalesce(e.fields->>'reason', '') AS reason,
		sum(coalesce(try_cast(e.fields->>'count' AS BIGINT), 1)) AS calls, epoch_us(max(e."at")) AS latest_us,
		CAST(quantile_cont(try_cast(e.fields->>'duration_ns' AS DOUBLE) / coalesce(try_cast(e.fields->>'count' AS BIGINT), 1), 0.5) AS BIGINT) AS p50,
		CAST(quantile_cont(try_cast(e.fields->>'duration_ns' AS DOUBLE) / coalesce(try_cast(e.fields->>'count' AS BIGINT), 1), 0.99) AS BIGINT) AS p99
	FROM events e WHERE ` + edgeRow(c) + `
	GROUP BY 1, 2, 3, 5, 6, 7, 8, 9
) g
ON CONFLICT (id) DO NOTHING`
}
