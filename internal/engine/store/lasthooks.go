//go:build cgo

package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// LastHooks is q's last hook event per session, by session: the runtime's own
// events, source "hook", as the index reads them from the spool. Two events at
// one time are ordered by id. Each row also holds when the session's last
// tool event (q.After's kinds) came, and a session with tool events but none
// of q.Kinds has a row with no kind, so a wait the list still holds can be set
// against the work done since. It holds the session's last event of q.Turns
// too, and the background tasks that event said still run. A session start a
// compaction made is none of its events (notCompaction).
//
// It is answered from the hook state the writer keeps (keptHooks) where that
// holds the whole of q, and read from the rows where it does not: an ask
// that reaches further back, or a moment before the fleet's latest event.
func (w *Writer) LastHooks(ctx context.Context, q spec.LastHooksAsk) ([]spec.LastHook, error) {
	if len(q.Kinds) == 0 {
		return nil, nil
	}
	got, kept, err := w.keptHooks(ctx, q)
	if err != nil || kept {
		return got, err
	}
	return w.readLastHooks(ctx, q)
}

// notCompaction holds a read of hook events to all but the session start a
// compaction makes, in mid-turn as at the prompt: it starts and ends no
// turn, so the event before it still says where the session is.
const notCompaction = "NOT (kind = '" + spec.SpoolSessionStart + "' AND coalesce(fields->>'source', '') = '" + spec.SourceCompact + "')"

// readLastHooks is LastHooks read from the rows.
func (w *Writer) readLastHooks(ctx context.Context, q spec.LastHooksAsk) (out []spec.LastHook, err error) {
	w.kinds.eventReads.Add(1)
	args := []any{q.Project, q.From.UTC(), q.To.UTC()}
	// in is the SQL that holds col to one of vals, false for none
	in := func(col string, vals []string) string {
		if len(vals) == 0 {
			return "false"
		}
		for _, v := range vals {
			args = append(args, v)
		}
		return col + " IN (?" + strings.Repeat(", ?", len(vals)-1) + ")"
	}
	narrowed := "true"
	if len(q.Sessions) > 0 {
		narrowed = in("session_id", q.Sessions)
	}
	kinds := in("kind", q.Kinds)
	tools := in("kind", q.After)
	turns := in("kind", q.Turns)
	after := in("a.kind", q.After)
	//nolint:gosec // only placeholders and fixed column names are joined in; every value is bound
	rows, err := w.s.db.QueryContext(ctx, `WITH h AS (
			SELECT id, "at", session_id, agent, kind, fields::VARCHAR AS fields FROM events
			WHERE project = ? AND src = 'hook' AND session_id <> '' AND "at" >= ? AND "at" <= ? AND `+notCompaction+` AND `+narrowed+`),
		l AS (SELECT * FROM h WHERE `+kinds+`
			QUALIFY row_number() OVER (PARTITION BY session_id ORDER BY "at" DESC, id DESC) = 1),
		t AS (SELECT session_id, arg_max(agent, "at") AS agent, max("at") AS "at" FROM h WHERE `+tools+` GROUP BY session_id),
		u AS (SELECT session_id, kind, "at", fields FROM h WHERE `+turns+`
			QUALIFY row_number() OVER (PARTITION BY session_id ORDER BY "at" DESC, id DESC) = 1)
		SELECT coalesce(l.session_id, t.session_id) AS session_id, coalesce(l.agent, t.agent), coalesce(l.kind, ''), l.fields, l."at",
			l.session_id IS NOT NULL AND EXISTS (SELECT 1 FROM h a
			WHERE a.session_id = l.session_id AND `+after+` AND (a."at" > l."at" OR (a."at" = l."at" AND a.id > l.id))), t."at",
			u.kind, u."at", u.fields
		FROM l FULL OUTER JOIN t ON t.session_id = l.session_id
		LEFT JOIN u ON u.session_id = coalesce(l.session_id, t.session_id) ORDER BY session_id`, args...)
	if err != nil {
		return nil, fmt.Errorf("read %s's last hook events: %w", q.Project, err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var h spec.LastHook
		var agent, fields, turn, turnFields sql.NullString
		var last, tool, turnAt sql.NullTime
		if err := rows.Scan(&h.Session, &agent, &h.Kind, &fields, &last, &h.After, &tool, &turn, &turnAt, &turnFields); err != nil {
			return nil, fmt.Errorf("read %s's last hook events: %w", q.Project, err)
		}
		h.Agent, h.At, h.Tool, h.Turn, h.TurnAt = agent.String, last.Time, tool.Time, turn.String, turnAt.Time
		if fields.Valid {
			var data struct {
				Why  string `json:"why"`
				Call string `json:"call"`
			}
			if err := json.Unmarshal([]byte(fields.String), &data); err != nil {
				return nil, fmt.Errorf("the data of %s's last %s: %w", h.Session, h.Kind, err)
			}
			h.Why, h.Call = data.Why, data.Call
		}
		if turnFields.Valid {
			var err error
			if h.Background, h.TurnWhy, h.Refused, err = readTurn(turnFields.String); err != nil {
				return nil, fmt.Errorf("the data of %s's last %s: %w", h.Session, h.Turn, err)
			}
		}
		out = append(out, h)
	}
	return out, rows.Err()
}
