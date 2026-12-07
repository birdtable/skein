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
// one time are ordered by id.
func (w *Writer) LastHooks(ctx context.Context, q spec.LastHooksAsk) (out []spec.LastHook, err error) {
	if len(q.Kinds) == 0 {
		return nil, nil
	}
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
	after := in("a.kind", q.After)
	//nolint:gosec // only placeholders and fixed column names are joined in; every value is bound
	rows, err := w.s.db.QueryContext(ctx, `WITH h AS (
			SELECT id, "at", session_id, agent, kind, fields::VARCHAR AS fields FROM events
			WHERE project = ? AND src = 'hook' AND session_id <> '' AND "at" >= ? AND "at" <= ? AND `+narrowed+`),
		l AS (SELECT * FROM h WHERE `+kinds+`
			QUALIFY row_number() OVER (PARTITION BY session_id ORDER BY "at" DESC, id DESC) = 1)
		SELECT l.session_id, l.agent, l.kind, l.fields, l."at", EXISTS (SELECT 1 FROM h a
			WHERE a.session_id = l.session_id AND `+after+` AND (a."at" > l."at" OR (a."at" = l."at" AND a.id > l.id)))
		FROM l ORDER BY l.session_id`, args...)
	if err != nil {
		return nil, fmt.Errorf("read %s's last hook events: %w", q.Project, err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var h spec.LastHook
		var agent, fields sql.NullString
		if err := rows.Scan(&h.Session, &agent, &h.Kind, &fields, &h.At, &h.After); err != nil {
			return nil, fmt.Errorf("read %s's last hook events: %w", q.Project, err)
		}
		h.Agent = agent.String
		if fields.Valid {
			var data struct {
				Why string `json:"why"`
			}
			if err := json.Unmarshal([]byte(fields.String), &data); err != nil {
				return nil, fmt.Errorf("the data of %s's last %s: %w", h.Session, h.Kind, err)
			}
			h.Why = data.Why
		}
		out = append(out, h)
	}
	return out, rows.Err()
}
