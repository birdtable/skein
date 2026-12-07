//go:build cgo

package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	transcriptfact "github.com/birdtable/skein/internal/kernel/fact"
	"github.com/birdtable/skein/schema/ddl"
	"github.com/birdtable/skein/schema/record"
)

// The rest of a note's facts, each keyed where its line starts, so the same
// line read again is the same row.

func (w factWrite) compactionsOf(f transcriptfact.Facts) error {
	for _, c := range f.Compactions {
		if err := w.stub(c.Session, c.At); err != nil {
			return err
		}
		if err := w.exec(`INSERT INTO compactions (source_id, at_offset, session_id, "at", trigger, pre_tokens, post_tokens, dropped)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`,
			w.source, c.Offset, c.Session, c.At.UTC(), null(c.Trigger), c.PreTokens, c.PostTokens, c.Dropped); err != nil {
			return fmt.Errorf("compaction at %d: %w", c.Offset, err)
		}
	}
	return nil
}

func (w factWrite) failuresOf(f transcriptfact.Facts) error {
	for _, x := range f.Failures {
		if err := w.stub(x.Session, x.At); err != nil {
			return err
		}
		if err := w.exec(`INSERT INTO failures (source_id, at_offset, session_id, "at", kind, detail) VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT DO NOTHING`, w.source, x.Offset, x.Session, x.At.UTC(), x.Kind, null(x.Detail)); err != nil {
			return fmt.Errorf("failure at %d: %w", x.Offset, err)
		}
	}
	return nil
}

// totalsOf keeps each session's totals of a model as its latest line gave
// them.
func (w factWrite) totalsOf(f transcriptfact.Facts) error {
	for _, x := range f.Totals {
		if err := w.stub(x.Session, x.At); err != nil {
			return err
		}
		if err := w.exec(`INSERT INTO session_totals (session_id, model, tokens_in, tokens_out, thinking, cache_read, cache_write,
				web_searches, cost_usd, lines_added, lines_removed, api_ms, api_ms_no_retry, tool_ms, "at", source_id, at_offset)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (session_id, model) DO UPDATE SET tokens_in = excluded.tokens_in, tokens_out = excluded.tokens_out,
				thinking = excluded.thinking, cache_read = excluded.cache_read, cache_write = excluded.cache_write,
				web_searches = excluded.web_searches, cost_usd = excluded.cost_usd, lines_added = excluded.lines_added,
				lines_removed = excluded.lines_removed, api_ms = excluded.api_ms, api_ms_no_retry = excluded.api_ms_no_retry,
				tool_ms = excluded.tool_ms, "at" = excluded."at", source_id = excluded.source_id, at_offset = excluded.at_offset
			WHERE excluded."at" >= session_totals."at"`,
			x.Session, x.Model, x.In, x.Out, x.Thinking, x.CacheRead, x.CacheWrite, x.WebSearches, x.CostUSD,
			x.LinesAdded, x.LinesRemoved, x.APIMillis, x.APIMillisNoRetry, x.ToolMillis, x.At.UTC(), w.source, x.Offset); err != nil {
			return fmt.Errorf("totals of %s: %w", x.Session, err)
		}
	}
	return nil
}

// workOf ends the work of the same kind it follows and starts its own,
// running to the next of that kind where one is held.
func (w factWrite) workOf(f transcriptfact.Facts) error {
	for _, x := range f.Work {
		if err := w.stub(x.Session, x.At); err != nil {
			return err
		}
		at := x.At.UTC()
		if err := w.exec(`UPDATE work SET to_at = ? WHERE session_id = ? AND how = ? AND from_at < ? AND (to_at IS NULL OR to_at > ?)`,
			at, x.Session, x.How, at, at); err != nil {
			return fmt.Errorf("work at %d: %w", x.Offset, err)
		}
		if err := w.exec(`INSERT INTO work (session_id, how, from_at, to_at, ticket, source_id, at_offset)
			VALUES (?, ?, ?, (SELECT min(from_at) FROM work WHERE session_id = ? AND how = ? AND from_at > ?), ?, ?, ?)
			ON CONFLICT DO NOTHING`, x.Session, x.How, at, x.Session, x.How, at, x.Ticket, w.source, x.Offset); err != nil {
			return fmt.Errorf("work at %d: %w", x.Offset, err)
		}
	}
	return nil
}

func (w factWrite) outcomesOf(f transcriptfact.Facts) error {
	for _, o := range f.Outcomes {
		if err := w.exec(`INSERT INTO outcomes (ticket, "at", kind, ref, machine, source_id, at_offset) VALUES (?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT DO NOTHING`, o.Ticket, o.At.UTC(), o.Kind, o.Ref, w.machine, w.source, o.Offset); err != nil {
			return fmt.Errorf("outcome at %d: %w", o.Offset, err)
		}
	}
	return nil
}

// artifactsOf writes each commit and pull request a session named as an
// artifact of it: a commit by its ref, its files, lines and ticket in
// native; a pull request by its repo and number, its ticket in native.
func (w factWrite) artifactsOf(f transcriptfact.Facts) error {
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
	for _, a := range all {
		if err := w.stub(a.session, a.at); err != nil {
			return err
		}
		native, err := json.Marshal(a.native)
		if err != nil {
			return err
		}
		if err := w.exec(`INSERT INTO artifacts (id, session_id, kind, external_system, external_id, "at", source_id, at_offset, native)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`,
			a.id, null(a.session), a.kind, a.system, a.external, a.at.UTC(), w.source, a.offset, string(native)); err != nil {
			return fmt.Errorf("artifact %s: %w", a.id, err)
		}
	}
	return nil
}

func (w factWrite) receivedOf(f transcriptfact.Facts) error {
	for _, r := range f.Received {
		if err := w.stub(r.Session, r.At); err != nil {
			return err
		}
		if err := w.exec(`INSERT INTO received (source_id, at_offset, seq, session_id, "at", from_name, text_sum, msg_id, line_bytes)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`,
			w.source, r.Offset, r.Seq, null(r.Session), r.At.UTC(), null(r.From), null(r.TextSum), null(r.MsgID), r.LineBytes); err != nil {
			return fmt.Errorf("received at %d: %w", r.Offset, err)
		}
	}
	return nil
}

func (w factWrite) backgroundsOf(f transcriptfact.Facts) error {
	for _, b := range f.Backgrounds {
		if err := w.stub(b.Session, b.At); err != nil {
			return err
		}
		if err := w.exec(`INSERT INTO backgrounds (action_id, session_id, kind, what, "at", ended_at, status, tokens, async, task_id, source_id, at_offset)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (action_id) DO UPDATE SET ended_at = excluded.ended_at, status = excluded.status, tokens = excluded.tokens,
				async = excluded.async, task_id = excluded.task_id`,
			b.Action, null(b.Session), b.Kind, null(b.What), b.At.UTC(), nullTime(b.EndedAt), b.Status, b.Tokens, b.Async, null(b.Task),
			w.source, b.Offset); err != nil {
			return fmt.Errorf("background %s: %w", b.Action, err)
		}
	}
	return nil
}

func (w factWrite) startsOf(f transcriptfact.Facts) error {
	for _, s := range f.Starts {
		if err := w.exec(`INSERT INTO starts (source_id, at_offset, "at") VALUES (?, ?, ?) ON CONFLICT DO NOTHING`,
			w.source, s.Offset, s.At.UTC()); err != nil {
			return fmt.Errorf("start at %d: %w", s.Offset, err)
		}
	}
	return nil
}

func (w factWrite) nowLinesOf(f transcriptfact.Facts) error {
	for _, n := range f.RunNows {
		w.agents[[2]string{n.Project, n.Agent}] = true
		if err := w.exec(`INSERT INTO now_lines (source_id, at_offset, "at", project, agent, ticket) VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT DO NOTHING`, w.source, n.Offset, n.At.UTC(), n.Project, n.Agent, null(n.Ticket)); err != nil {
			return fmt.Errorf("NOW line at %d: %w", n.Offset, err)
		}
	}
	return nil
}

func (w factWrite) jobTakesOf(f transcriptfact.Facts) error {
	for _, k := range f.JobTakes {
		if err := w.exec(`INSERT INTO job_takes (source_id, at_offset, project, "by", job, command, started_at, ended_at, waited_s)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`,
			w.source, k.Offset, null(k.Project), null(k.By), k.Job, k.Command, k.StartedAt.UTC(), k.EndedAt.UTC(), k.WaitedS); err != nil {
			return fmt.Errorf("job take at %d: %w", k.Offset, err)
		}
	}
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
func (w factWrite) nowWork() error {
	for k := range w.agents {
		if err := w.exec(`DELETE FROM now_work WHERE project = ? AND agent = ?`, k[0], k[1]); err != nil {
			return err
		}
		view, err := nowWorkView()
		if err != nil {
			return err
		}
		if err := w.exec(`INSERT INTO now_work BY NAME SELECT * FROM (`+view+`) WHERE project = ? AND agent = ?`, k[0], k[1]); err != nil {
			return fmt.Errorf("now_work of %s in %s: %w", k[1], k[0], err)
		}
	}
	return nil
}
