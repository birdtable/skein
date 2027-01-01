//go:build cgo

package store

import (
	"cmp"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"

	"github.com/birdtable/skein/internal/kernel/agentmarks"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/schema/ddl"
	"github.com/birdtable/skein/schema/record"
)

// sourceHook is the kind of the source row a machine's hook decisions point
// at: they are decided here, not read from a file or a feed.
const sourceHook = "hook"

// sourcesTable is the record's sources, which every decision points into,
// as schema/ddl renders it for DuckDB, made only where it is missing, its
// sequence too. Its id is numbered by that sequence, so it is two
// statements, which recordTable refuses.
func sourcesTable() (string, error) {
	for _, t := range record.Tables() {
		if t.Name != "sources" {
			continue
		}
		s, err := ddl.Render(ddl.DuckDB, []record.Table{t})
		if err != nil {
			return "", err
		}
		return s, nil
	}
	return "", errors.New("the record holds no table sources")
}

// The statements a hook's decision runs, hot (hot.go): each is prepared once
// a connection and not planned on every call.
//
// decisionInsert puts a decision decisionSeen has just said is not held.
const decisionInsert = `INSERT INTO decisions
	(id, run_id, kind, "by", rule_key, hook_name, outcome, asked_at, decided_at, source_id)
	VALUES (?, ?, 'guard', 'skein', ?, ?, ?, ?, ?, ?)`

var (
	decisionSeen   = hot(`SELECT count(*) FROM decisions WHERE id = ?`)           //nolint:gochecknoglobals // a statement's text, hot (hot.go)
	decisionRow    = hot(decisionInsert)                                          //nolint:gochecknoglobals // a statement's text, hot (hot.go)
	hookSourceRead = hot(`SELECT id FROM sources WHERE machine = ? AND kind = ?`) //nolint:gochecknoglobals // a statement's text, hot (hot.go)
)

// PutDecision writes d as one row of the fleet's decisions, found by its id:
// the same question put again changes nothing. The row, its line on its
// machine's chain, the events recorded in giving it, each as PutEvent writes
// one, and, the first time, the machine's source it points at are written in
// one transaction, so a guarded call waits for one commit and none of them is
// there without the others. Refused before it, as spec.ErrRefusedRow: a
// decision with no id, project, machine or outcome, an event PutEvent would
// refuse, and one that moves its agent's state, which PutEvent alone moves
// with it.
func (w *Writer) PutDecision(ctx context.Context, d spec.Decision, events []spec.EventPut) error {
	switch {
	case d.Project == "":
		return errNoProject
	case d.ID == "" || d.Machine == "" || d.Outcome == "":
		return fmt.Errorf("%w: a decision names its id, its machine and its outcome, and %q on %q ends %q", spec.ErrRefusedRow, d.ID, d.Machine, d.Outcome)
	case d.Asked.IsZero():
		return fmt.Errorf("%w: the decision %s has no time it was asked", spec.ErrRefusedRow, d.ID)
	}
	writes := make([]write, 0, len(events)+1)
	for _, p := range events {
		if _, moves := agentmarks.OfEvent(p.Event); moves {
			return fmt.Errorf("%w: the event %s moves its agent's state, and comes with the decision %s", spec.ErrRefusedRow, p.Event.ID, d.ID)
		}
		wr, err := eventWrite(p.Event, p.Payload)
		if err != nil {
			return err
		}
		writes = append(writes, w.keepingHooks(wr, p.Event))
	}
	return w.queue(ctx, inOrder(append(writes, decisionWrite(d))))
}

// decisionWrite is the write of d's row, its source and its line.
func decisionWrite(d spec.Decision) write {
	return func(ctx context.Context, tx *sql.Tx) error {
		var put int
		if err := tx.QueryRowContext(ctx, decisionSeen, d.ID).Scan(&put); err != nil || put > 0 {
			return err
		}
		source, err := hookSource(ctx, tx, d)
		if err != nil {
			return fmt.Errorf("the source of the decision %s: %w", d.ID, err)
		}
		_, err = tx.ExecContext(ctx, decisionRow,
			d.ID, null(d.Run), null(d.Rule), null(d.Hook), d.Outcome, d.Asked.UTC(), nullTime(d.Decided), source)
		if err != nil {
			return fmt.Errorf("put the decision %s: %w", d.ID, refusedRow(err))
		}
		return chainWrite(ctx, tx, d.Project, spec.LedgerEntry{Machine: d.Machine, At: cmp.Or(d.Decided, d.Asked),
			Action: spec.LedgerDecision, Reason: d.Outcome + " " + d.ID, Agent: d.Agent})
	}
}

// AnswerID is the id of the decisions row that answers ask: one per ask,
// so the first answer decides it and a second changes nothing.
func AnswerID(ask string) string { return "answer:" + ask }

// putAnswer keeps n, a note that answers the ask n.Decides, as that
// question's decision, in the transaction that holds the note: kind answer,
// by its sender, asked when the ask's first notice was made (else as the
// note was sent), decided as it was sent, the text by its digest and the
// agent whose opinion it took. Its line on the chain is about the asker,
// the agent the note goes to. An ask answered already keeps its answer, which
// is returned, and nothing is written.
func putAnswer(ctx context.Context, tx *sql.Tx, n spec.HeldNote) (*spec.AskAnswer, error) {
	id := AnswerID(n.Decides)
	stands := spec.AskAnswer{Ask: n.Decides}
	var opinion sql.NullString
	switch err := tx.QueryRowContext(ctx, `SELECT "by", decided_at, opinion FROM decisions WHERE id = ?`, id).Scan(&stands.By, &stands.At, &opinion); {
	case err == nil:
		stands.At, stands.Opinion = stands.At.UTC(), opinion.String
		return &stands, nil
	case !errors.Is(err, sql.ErrNoRows):
		return nil, fmt.Errorf("read the answer to %s: %w", n.Decides, err)
	}
	var asked sql.NullTime
	if err := tx.QueryRowContext(ctx, `SELECT min(created_at) FROM notices WHERE project = ? AND ask = ?`,
		n.Project, n.Decides).Scan(&asked); err != nil {
		return nil, fmt.Errorf("when %s was asked: %w", n.Decides, err)
	}
	at := n.At.UTC()
	if asked.Valid {
		at = asked.Time.UTC()
	}
	source, err := hookSource(ctx, tx, spec.Decision{Machine: n.Machine, Asked: at})
	if err != nil {
		return nil, fmt.Errorf("the source of the answer to %s: %w", n.Decides, err)
	}
	sum := sha256.Sum256([]byte(n.Text))
	if _, err := tx.ExecContext(ctx, `INSERT INTO decisions
		(id, kind, "by", outcome, asked_at, decided_at, source_id, digest, opinion)
		VALUES (?, 'answer', ?, 'answered', ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO NOTHING`,
		id, n.From, at, n.At.UTC(), source, hex.EncodeToString(sum[:]), null(n.Opinion)); err != nil {
		return nil, fmt.Errorf("put the answer to %s: %w", n.Decides, refusedRow(err))
	}
	return nil, chainWrite(ctx, tx, n.Project, spec.LedgerEntry{Machine: n.Machine, At: n.At,
		Action: spec.LedgerDecision, Reason: spec.DecisionAnswered + " " + n.Decides, Agent: n.Agent, By: n.From})
}

// DenyDecision is TurnToDeny, where any other row, and an id with none, is
// left as it is and is no error.
func (w *Writer) DenyDecision(ctx context.Context, d spec.Decision) error {
	err := w.TurnToDeny(ctx, d)
	if way, _ := errors.AsType[*spec.DecisionInTheWay](err); way != nil {
		err = nil
	}
	return err
}

// TurnToDeny turns the allow in d's row into a deny: the answer was ready
// too late for its hook, which refused the call. The row and its deny line
// on its machine's chain, about d's agent at d.Decided, are written in one
// transaction, so the chain never holds only the allow. A row that says deny
// is done already and adds no line; any other, and an id with none, is a
// *spec.DecisionInTheWay, and nothing is written.
func (w *Writer) TurnToDeny(ctx context.Context, d spec.Decision) error {
	switch {
	case d.Project == "":
		return errNoProject
	case d.ID == "" || d.Machine == "":
		return fmt.Errorf("%w: a denied decision names its id and its machine, and %q on %q does not", spec.ErrRefusedRow, d.ID, d.Machine)
	}
	return w.queue(ctx, func(ctx context.Context, tx *sql.Tx) error {
		var outcome string
		if err := tx.QueryRowContext(ctx, `SELECT outcome FROM decisions WHERE id = ?`, d.ID).Scan(&outcome); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("read the decision %s: %w", d.ID, err)
		}
		switch outcome {
		case spec.DecisionAllow:
		case spec.DecisionDeny:
			return nil
		default:
			return &spec.DecisionInTheWay{ID: d.ID, Outcome: outcome}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE decisions SET outcome = ? WHERE id = ? AND outcome = ?`,
			spec.DecisionDeny, d.ID, spec.DecisionAllow); err != nil {
			return fmt.Errorf("deny the decision %s: %w", d.ID, err)
		}
		return chainWrite(ctx, tx, d.Project, spec.LedgerEntry{Machine: d.Machine, At: cmp.Or(d.Decided, d.Asked),
			Action: spec.LedgerDecision, Reason: spec.DecisionDeny + " " + d.ID, Agent: d.Agent})
	})
}
