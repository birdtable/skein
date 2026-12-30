//go:build cgo

package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	transcriptfact "github.com/birdtable/skein/internal/kernel/fact"
	"github.com/birdtable/skein/schema/ddl"
	"github.com/birdtable/skein/schema/record"
)

// The rest of a note's facts, each keyed where its line starts, so the same
// line read again is the same row.

func (w *factWrite) compactionsOf(f transcriptfact.Facts) error {
	st, rows := stubs(), newBatch(`INSERT INTO compactions (source_id, at_offset, session_id, "at", trigger, pre_tokens, post_tokens, dropped)
			VALUES `, ` ON CONFLICT DO NOTHING`, 8)
	for _, c := range f.Compactions {
		w.stub(st, c.Session, c.At)
		rows.add([]any{c.Offset}, w.source, c.Offset, c.Session, c.At.UTC(), null(c.Trigger), c.PreTokens, c.PostTokens, c.Dropped)
	}
	w.emit("the compactions", st, rows)
	return nil
}

func (w *factWrite) failuresOf(f transcriptfact.Facts) error {
	st, rows := stubs(), newBatch(`INSERT INTO failures (source_id, at_offset, session_id, "at", kind, detail) VALUES `, `
			ON CONFLICT DO NOTHING`, 6)
	for _, x := range f.Failures {
		w.stub(st, x.Session, x.At)
		rows.add([]any{x.Offset}, w.source, x.Offset, x.Session, x.At.UTC(), x.Kind, null(x.Detail))
	}
	w.emit("the failures", st, rows)
	return nil
}

// totalsOf keeps each session's totals of a model as its latest line gave
// them.
func (w *factWrite) totalsOf(f transcriptfact.Facts) error {
	st, rows := stubs(), newBatch(`INSERT INTO session_totals (session_id, model, tokens_in, tokens_out, thinking, cache_read, cache_write,
				web_searches, cost_usd, lines_added, lines_removed, api_ms, api_ms_no_retry, tool_ms, "at", source_id, at_offset)
			VALUES `, `
			ON CONFLICT (session_id, model) DO UPDATE SET tokens_in = excluded.tokens_in, tokens_out = excluded.tokens_out,
				thinking = excluded.thinking, cache_read = excluded.cache_read, cache_write = excluded.cache_write,
				web_searches = excluded.web_searches, cost_usd = excluded.cost_usd, lines_added = excluded.lines_added,
				lines_removed = excluded.lines_removed, api_ms = excluded.api_ms, api_ms_no_retry = excluded.api_ms_no_retry,
				tool_ms = excluded.tool_ms, "at" = excluded."at", source_id = excluded.source_id, at_offset = excluded.at_offset
			WHERE excluded."at" >= session_totals."at"`, 17)
	for _, x := range f.Totals {
		w.stub(st, x.Session, x.At)
		rows.add([]any{x.Session, x.Model}, x.Session, x.Model, x.In, x.Out, x.Thinking, x.CacheRead, x.CacheWrite, x.WebSearches, x.CostUSD,
			x.LinesAdded, x.LinesRemoved, x.APIMillis, x.APIMillisNoRetry, x.ToolMillis, x.At.UTC(), w.source, x.Offset)
	}
	w.emit("the totals", st, rows)
	return nil
}

// workChain closes the work a piece follows at the piece's own start: the
// rows of the sessions and kinds the pieces name, each one's end the start
// of the next of its kind, lowered and never raised or filled where none
// follows. It is what a piece's two statements, one that ended the work of
// its kind before it and one that ran its own to the next, made of the
// rows, as one statement for all the pieces: the rows are put first, with
// no end, and this reads them all.
const workChain = `UPDATE work SET to_at = n.next FROM (
		SELECT session_id, how, from_at, lead(from_at) OVER (PARTITION BY session_id, how ORDER BY from_at) AS next
		FROM work WHERE (session_id, how) IN (SELECT session_id, how FROM (VALUES %s) AS t(session_id, how))) AS n
	WHERE work.session_id = n.session_id AND work.how = n.how AND work.from_at = n.from_at
		AND n.next IS NOT NULL AND (work.to_at IS NULL OR work.to_at > n.next)`

// workOf puts the work the pieces name in one statement of many rows, and
// closes each kind's chain in one more: the rows a piece read were its
// predecessors', and the chain is read once they are all in.
func (w *factWrite) workOf(f transcriptfact.Facts) error {
	st := stubs()
	for _, x := range f.Work {
		w.stub(st, x.Session, x.At)
	}
	w.emit("the work's sessions", st)
	rows := newBatch(`INSERT INTO work (session_id, how, from_at, to_at, ticket, source_id, at_offset) VALUES `, `
			ON CONFLICT DO NOTHING`, 7)
	var pairs [][2]string
	seen := map[[2]string]bool{}
	for _, x := range f.Work {
		at := x.At.UTC()
		rows.add([]any{x.Session, x.How, at.UnixNano()}, x.Session, x.How, at, nil, x.Ticket, w.source, x.Offset)
		if p := [2]string{x.Session, x.How}; !seen[p] {
			seen[p] = true
			pairs = append(pairs, p)
		}
	}
	w.emit("the work", rows)
	for start := 0; start < len(pairs); start += batchRows {
		chunk := pairs[start:min(start+batchRows, len(pairs))]
		tuples := strings.TrimSuffix(strings.Repeat("(?, ?), ", len(chunk)), ", ")
		args := make([]any, 0, 2*len(chunk))
		for _, p := range chunk {
			args = append(args, p[0], p[1])
		}
		w.exec("the work's ends", fmt.Sprintf(workChain, tuples), args...)
	}
	return nil
}

func (w *factWrite) outcomesOf(f transcriptfact.Facts) error {
	rows := newBatch(`INSERT INTO outcomes (ticket, "at", kind, ref, machine, source_id, at_offset) VALUES `, `
			ON CONFLICT DO NOTHING`, 7)
	for _, o := range f.Outcomes {
		at := o.At.UTC()
		rows.add([]any{o.Ticket, at.UnixNano(), o.Kind, o.Ref}, o.Ticket, at, o.Kind, o.Ref, w.machine, w.source, o.Offset)
	}
	w.emit("the outcomes", rows)
	return nil
}

// artifactsOf writes each commit and pull request a session named as an
// artifact of it: a commit by its ref, its files, lines and ticket in
// native; a pull request by its repo and number, its ticket in native.
func (w *factWrite) artifactsOf(f transcriptfact.Facts) error {
	type out struct {
		id, kind, system, external, session string
		at                                  time.Time
		offset                              int64
		native                              any
	}
	var all []out
	for _, c := range f.Commits {
		all = append(all, out{"commit:" + c.Ref, "commit", "git", c.Ref, c.Session, c.At, c.Offset, map[string]any{
			"files": c.Files, "added": c.Added, "removed": c.Removed, "ticket": c.Ticket}})
	}
	for _, p := range f.PRs {
		ref := fmt.Sprintf("%s#%d", p.Repo, p.Number)
		all = append(all, out{"pr:" + ref, "pr", "github", ref, p.Session, p.At, p.Offset, map[string]any{"ticket": p.Ticket}})
	}
	st, rows := stubs(), newBatch(`INSERT INTO artifacts (id, session_id, kind, external_system, external_id, "at", source_id, at_offset, native)
			VALUES `, ` ON CONFLICT DO NOTHING`, 9)
	for _, a := range all {
		w.stub(st, a.session, a.at)
		native, err := json.Marshal(a.native)
		if err != nil {
			return err
		}
		rows.add([]any{a.id}, a.id, null(a.session), a.kind, a.system, a.external, a.at.UTC(), w.source, a.offset, string(native))
	}
	w.emit("the artifacts", st, rows)
	return nil
}

func (w *factWrite) receivedOf(f transcriptfact.Facts) error {
	st, rows := stubs(), newBatch(`INSERT INTO received (source_id, at_offset, seq, session_id, "at", from_name, text_sum, msg_id, line_bytes)
			VALUES `, ` ON CONFLICT DO NOTHING`, 9)
	for _, r := range f.Received {
		w.stub(st, r.Session, r.At)
		rows.add([]any{r.Offset, r.Seq}, w.source, r.Offset, r.Seq, null(r.Session), r.At.UTC(), null(r.From), null(r.TextSum), null(r.MsgID), r.LineBytes)
	}
	w.emit("the messages received", st, rows)
	return nil
}

func (w *factWrite) backgroundsOf(f transcriptfact.Facts) error {
	st, rows := stubs(), newBatch(`INSERT INTO backgrounds (action_id, session_id, kind, what, "at", ended_at, status, tokens, async, task_id, source_id, at_offset)
			VALUES `, `
			ON CONFLICT (action_id) DO UPDATE SET ended_at = excluded.ended_at, status = excluded.status, tokens = excluded.tokens,
				async = excluded.async, task_id = excluded.task_id`, 12)
	for _, b := range f.Backgrounds {
		w.stub(st, b.Session, b.At)
		rows.add([]any{b.Action}, b.Action, null(b.Session), b.Kind, null(b.What), b.At.UTC(), nullTime(b.EndedAt), b.Status, b.Tokens, b.Async, null(b.Task),
			w.source, b.Offset)
	}
	w.emit("the background tasks", st, rows)
	return nil
}

func (w *factWrite) startsOf(f transcriptfact.Facts) error {
	rows := newBatch(`INSERT INTO starts (source_id, at_offset, "at") VALUES `, ` ON CONFLICT DO NOTHING`, 3)
	for _, s := range f.Starts {
		rows.add([]any{s.Offset}, w.source, s.Offset, s.At.UTC())
	}
	w.emit("the starts", rows)
	return nil
}

func (w *factWrite) nowLinesOf(f transcriptfact.Facts) error {
	rows := newBatch(`INSERT INTO now_lines (source_id, at_offset, "at", project, agent, ticket) VALUES `, `
			ON CONFLICT DO NOTHING`, 6)
	for _, n := range f.RunNows {
		w.agents[[2]string{n.Project, n.Agent}] = true
		rows.add([]any{n.Offset}, w.source, n.Offset, n.At.UTC(), n.Project, n.Agent, null(n.Ticket))
	}
	w.emit("the NOW lines", rows)
	return nil
}

func (w *factWrite) jobTakesOf(f transcriptfact.Facts) error {
	rows := newBatch(`INSERT INTO job_takes (source_id, at_offset, project, "by", job, command, started_at, ended_at, waited_s)
			VALUES `, ` ON CONFLICT DO NOTHING`, 9)
	for _, k := range f.JobTakes {
		rows.add([]any{k.Offset}, w.source, k.Offset, null(k.Project), null(k.By), k.Job, k.Command, k.StartedAt.UTC(), k.EndedAt.UTC(), k.WaitedS)
	}
	w.emit("the job takes", rows)
	return nil
}

// nowWorkView is now_work_v's query as DuckDB reads it: the rule now_work
// holds the rows of, which the fleet's database keeps no view of.
var nowWorkView = sync.OnceValues(func() (string, error) { //nolint:gochecknoglobals // the record's query, rendered once and read only
	i := slices.IndexFunc(record.Views(), func(v record.View) bool { return v.Name == "now_work_v" })
	if i < 0 {
		return "", errors.New("the record holds no view now_work_v")
	}
	return ddl.RenderJSON(ddl.DuckDB, record.Views()[i].SQL)
})

// nowWork writes again the now_work rows of each agent the note wrote NOW
// lines or a main session of, as now_work_v says them.
func (w *factWrite) nowWork() error {
	for k := range w.agents {
		view, err := nowWorkView()
		if err != nil {
			return err
		}
		what := fmt.Sprintf("now_work of %s in %s", k[1], k[0])
		w.exec(what, `DELETE FROM now_work WHERE project = ? AND agent = ?`, k[0], k[1])
		w.exec(what, `INSERT INTO now_work BY NAME SELECT * FROM (`+view+`) WHERE project = ? AND agent = ?`, k[0], k[1])
	}
	return nil
}
