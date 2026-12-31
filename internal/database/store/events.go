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
	"strings"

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
	if binder := w.startsBy(e); binder != nil {
		return w.putStart(ctx, binder, e, payload)
	}
	wr, err := eventWrite(e, payload)
	if err != nil {
		return err
	}
	wr = w.keepingHooks(wr, e)
	m, ok := agentmarks.OfEvent(e)
	if !ok {
		return w.queueOn(ctx, q, l, eventsTable, wr)
	}
	return w.changing(ctx, []agentMove{{e.Project, e.Agent, m}}, func(states []spec.AgentStateChange, told func(error)) error {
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
		if _, err := tx.ExecContext(ctx, `INSERT INTO content (digest, bytes) VALUES (?, ?)
			ON CONFLICT (digest) DO NOTHING`, e.DataBlob, payload); err != nil {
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

// An event's row is eventHead, a tuple of eventWidth values (eventArgs) and
// eventTail: a row whose id is held is left as it is. The machine's events
// go in as one statement of many rows (PutMachineEvents).
const (
	eventHead = `INSERT INTO events
		(id, "at", session_id, step_id, run_id, project, agent, kind, native, src, fields,
		config_version_id, machine, cwd, start_id, instance_of, runtime, runtime_version,
		pid, pid_start, data_digest, data_bytes)
		VALUES `
	eventTail  = ` ON CONFLICT (id) DO NOTHING`
	eventWidth = 22
)

// eventRow is one event's row: hot, as every hook puts some.
var eventRow = hot(eventHead + "(" + strings.TrimSuffix(strings.Repeat("?, ", eventWidth), ", ") + ")" + eventTail) //nolint:gochecknoglobals // a statement's text, hot (hot.go)

// insertEvent puts e's row in tx, its data fields. A row with e's id is
// left as it is.
func insertEvent(ctx context.Context, tx *sql.Tx, e spec.SpoolEvent, fields sql.NullString) error {
	_, err := tx.ExecContext(ctx, eventRow, eventArgs(e, fields)...)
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
