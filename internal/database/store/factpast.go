//go:build cgo

package store

// The Past of a transcript's rows, as the index's statements read it,
// over the record's tables: a call's sidechain is in its native, a tool
// call's call is api_call_id, and every time is read in milliseconds, as
// the index kept them.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	transcriptfact "github.com/birdtable/skein/internal/kernel/fact"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// mainCalls is the main thread's calls of a source and their tool calls:
// a sidechain's are a subagent's.
const (
	mainJoin  = `api_calls c JOIN tool_calls a ON a.api_call_id = c.id`
	mainWhere = ` WHERE c.source_id = $1 AND a.source_id = $1 AND NOT coalesce(CAST(json_extract(c.native, '$.sidechain') AS BOOLEAN), false)`
	mainCalls = mainJoin + mainWhere
)

const (
	pastMinutes = `WITH c AS (SELECT epoch_ms("at") // 60000 AS m, tokens_in, tokens_out, cache_read, cache_write AS cw, sc,
	                  tokens_in + cache_read + cache_write AS ctx,
	                  row_number() OVER (PARTITION BY epoch_ms("at") // 60000, sc ORDER BY at_offset DESC) AS rn
	             FROM (SELECT *, coalesce(CAST(json_extract(native, '$.sidechain') AS BOOLEAN), false) AS sc
	                     FROM api_calls WHERE source_id = $1)),
	     cm AS (SELECT m, sum(tokens_in)::BIGINT i, sum(tokens_out)::BIGINT o, sum(cache_read)::BIGINT r, sum(cw)::BIGINT w,
	                   count(*) FILTER (WHERE NOT sc) replies, max(CASE WHEN NOT sc AND rn = 1 THEN ctx END) ctx
	              FROM c GROUP BY m),
	     a AS (SELECT epoch_ms(a."at") // 60000 AS m, epoch_ms(a.ended_at) // 60000 AS e, a.ok FROM ` + mainCalls + `),
	     t AS (SELECT m, count(*) tools FROM a GROUP BY m),
	     x AS (SELECT e AS m, count(*) errors FROM a WHERE NOT ok GROUP BY e),
	     p AS (SELECT epoch_ms(started_at) // 60000 AS m, count(*) turns FROM steps WHERE source_id = $1 GROUP BY 1),
	     k AS (SELECT m FROM cm UNION SELECT m FROM t UNION SELECT m FROM x UNION SELECT m FROM p)
	SELECT k.m, coalesce(p.turns, 0), coalesce(cm.replies, 0), coalesce(t.tools, 0), coalesce(x.errors, 0),
	       coalesce(cm.i, 0), coalesce(cm.o, 0), coalesce(cm.r, 0), coalesce(cm.w, 0), cm.ctx
	  FROM k LEFT JOIN cm USING (m) LEFT JOIN t USING (m) LEFT JOIN x USING (m) LEFT JOIN p USING (m) ORDER BY k.m`
	pastSteps = `SELECT id, at_ms, tool, target, ok, ended_ms FROM (
	  SELECT a.id, epoch_ms(a."at") AS at_ms, a.tool, a.target, a.ok, epoch_ms(a.ended_at) AS ended_ms, a.at_offset, a.rowid AS r
	    FROM ` + mainCalls + ` QUALIFY row_number() OVER (ORDER BY a.at_offset DESC, a.rowid DESC) <= $2)
	 ORDER BY at_offset, r`
	pastSent = `SELECT action_id, to_name, summary, text_sum, msg_id, ok, line_bytes, at_ms, at_offset FROM (
	  SELECT m.action_id, json_extract_string(m.native, '$.to_name') AS to_name, json_extract_string(m.native, '$.summary') AS summary,
	         json_extract_string(m.native, '$.text_sum') AS text_sum, json_extract_string(m.native, '$.msg_id') AS msg_id,
	         CAST(json_extract(m.native, '$.ok') AS BOOLEAN) AS ok, CAST(json_extract(m.native, '$.line_bytes') AS BIGINT) AS line_bytes,
	         epoch_ms(a."at") AS at_ms, a.at_offset, a.rowid AS r
	    FROM ` + mainJoin + ` JOIN messages m ON m.action_id = a.id` + mainWhere + `
	   QUALIFY row_number() OVER (ORDER BY a.at_offset DESC, a.rowid DESC) <= $2)
	 ORDER BY at_offset, r`
	pastReceived = `SELECT session_id, from_name, text_sum, msg_id, seq, epoch_ms("at"), line_bytes, at_offset FROM (
	  SELECT * FROM received WHERE source_id = $1 QUALIFY row_number() OVER (ORDER BY at_offset DESC, seq DESC) <= $2) ORDER BY at_offset, seq`
	pastCompactions = `SELECT epoch_ms("at") FROM compactions WHERE source_id = $1 ORDER BY at_offset`
	pastStarts      = `SELECT epoch_ms("at") FROM starts WHERE source_id = $1 ORDER BY at_offset`
	pastMCP         = `SELECT epoch_ms(a."at") // 3600000 * 3600000, a.tool, count(*), count(*) FILTER (WHERE NOT a.ok), max(epoch_ms(a."at"))
	  FROM ` + mainCalls + ` AND a.mcp_server IS NOT NULL GROUP BY 1, 2 ORDER BY 1, 2`
	pastBackgrounds = `SELECT action_id, session_id, kind, what, status, task_id, epoch_ms("at"), epoch_ms(ended_at), tokens, async, at_offset
	  FROM backgrounds WHERE source_id = $1 ORDER BY at_offset, rowid`
)

// pastOf is what source's rows hold, as transcriptfact.Fold says: the newest steps
// and messages of each that read names, all of them for 0.
func pastOf(ctx context.Context, tx *sql.Tx, source int64, read spec.FactRead) (transcriptfact.Past, error) {
	var p transcriptfact.Past
	for _, q := range []struct {
		what, st string
		n        int
		scan     func(*sql.Rows) error
	}{
		{"minutes", pastMinutes, -1, minutesInto(&p)},
		{"steps", pastSteps, read.Steps, stepsInto(&p)},
		{"sent", pastSent, read.Messages, sentInto(&p)},
		{"received", pastReceived, read.Messages, receivedInto(&p)},
		{"compactions", pastCompactions, -1, timesInto(&p.Compactions)},
		{"starts", pastStarts, -1, timesInto(&p.Starts)},
		{"mcp", pastMCP, -1, mcpInto(&p)},
		{"backgrounds", pastBackgrounds, -1, backgroundsInto(&p)},
	} {
		args := []any{source}
		if q.n >= 0 {
			args = append(args, limitOf(q.n))
		}
		if err := pastRows(ctx, tx, q.st, args, q.scan); err != nil {
			return transcriptfact.Past{}, fmt.Errorf("the past %s of source %d: %w", q.what, source, err)
		}
	}
	return p, nil
}

// limitOf is n as a row_number bound, every row for 0 or less.
func limitOf(n int) int64 {
	if n <= 0 {
		return 1 << 62
	}
	return int64(n)
}

func pastRows(ctx context.Context, tx *sql.Tx, st string, args []any, scan func(*sql.Rows) error) (err error) {
	rows, err := tx.QueryContext(ctx, st, args...)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		if err := scan(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

// msAt is v Unix milliseconds in UTC, the zero time for NULL.
func msAt(v sql.NullInt64) time.Time {
	if !v.Valid {
		return time.Time{}
	}
	return time.UnixMilli(v.Int64).UTC()
}

func minutesInto(p *transcriptfact.Past) func(*sql.Rows) error {
	return func(r *sql.Rows) error {
		var m transcriptfact.Minute
		var minute int64
		var context sql.NullInt64
		if err := r.Scan(&minute, &m.Turns, &m.Replies, &m.Tools, &m.Errors, &m.In, &m.Out, &m.CacheRead, &m.CacheWrite, &context); err != nil {
			return err
		}
		m.At, m.Context, m.HasContext = time.UnixMilli(minute*60000).UTC(), context.Int64, context.Valid
		p.Minutes = append(p.Minutes, m)
		return nil
	}
}

func stepsInto(p *transcriptfact.Past) func(*sql.Rows) error {
	return func(r *sql.Rows) error {
		var a transcriptfact.Action
		var when, ended sql.NullInt64
		var target sql.NullString
		var ok sql.NullBool
		if err := r.Scan(&a.ID, &when, &a.Tool, &target, &ok, &ended); err != nil {
			return err
		}
		a.At, a.Target, a.OK, a.EndedAt = msAt(when), target.String, boolOf(ok), msAt(ended)
		p.Steps = append(p.Steps, a)
		return nil
	}
}

func sentInto(p *transcriptfact.Past) func(*sql.Rows) error {
	return func(r *sql.Rows) error {
		var m transcriptfact.Sent
		var to, summary, sum, id sql.NullString
		var ok sql.NullBool
		var n, when sql.NullInt64
		if err := r.Scan(&m.Action, &to, &summary, &sum, &id, &ok, &n, &when, &m.Offset); err != nil {
			return err
		}
		m.ToName, m.Summary, m.TextSum, m.MsgID, m.OK, m.LineBytes, m.At = to.String, summary.String, sum.String, id.String, boolOf(ok), n.Int64, msAt(when)
		p.Sent = append(p.Sent, m)
		return nil
	}
}

func receivedInto(p *transcriptfact.Past) func(*sql.Rows) error {
	return func(r *sql.Rows) error {
		var m transcriptfact.Received
		var session, from, sum, id sql.NullString
		var when sql.NullInt64
		if err := r.Scan(&session, &from, &sum, &id, &m.Seq, &when, &m.LineBytes, &m.Offset); err != nil {
			return err
		}
		m.Session, m.From, m.TextSum, m.MsgID, m.At = session.String, from.String, sum.String, id.String, msAt(when)
		p.Received = append(p.Received, m)
		return nil
	}
}

func timesInto(to *[]time.Time) func(*sql.Rows) error {
	return func(r *sql.Rows) error {
		var when sql.NullInt64
		if err := r.Scan(&when); err != nil {
			return err
		}
		*to = append(*to, msAt(when))
		return nil
	}
}

func mcpInto(p *transcriptfact.Past) func(*sql.Rows) error {
	return func(r *sql.Rows) error {
		var h transcriptfact.MCPHour
		var hour, last sql.NullInt64
		if err := r.Scan(&hour, &h.Tool, &h.Calls, &h.Errors, &last); err != nil {
			return err
		}
		h.Hour, h.Last = msAt(hour), msAt(last)
		p.MCP = append(p.MCP, h)
		return nil
	}
}

func backgroundsInto(p *transcriptfact.Past) func(*sql.Rows) error {
	return func(r *sql.Rows) error {
		var b transcriptfact.Background
		var session, what, task sql.NullString
		var when, ended, tokens sql.NullInt64
		if err := r.Scan(&b.Action, &session, &b.Kind, &what, &b.Status, &task, &when, &ended, &tokens, &b.Async, &b.Offset); err != nil {
			return err
		}
		b.Session, b.What, b.Task, b.At, b.EndedAt = session.String, what.String, task.String, msAt(when), msAt(ended)
		if tokens.Valid {
			b.Tokens = &tokens.Int64
		}
		p.Backgrounds = append(p.Backgrounds, b)
		return nil
	}
}

// boolOf is v, nil when NULL.
func boolOf(v sql.NullBool) *bool {
	if !v.Valid {
		return nil
	}
	return &v.Bool
}
