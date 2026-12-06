package index

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/fact"
)

// twoAgents is an index of two main sessions on two agents, one with a
// subagent, and a few hook events.
func twoAgents(t *testing.T) (*Index, string, []FileID) {
	t.Helper()
	dir := t.TempDir()
	x := open(t, dir)
	folder := t.TempDir()
	hub := session("hub-1", 120, t0) // two minutes of calls
	builder := session("b-1", 30, t0.Add(time.Hour))
	builder.Sessions[0].Agent = "builder-2"
	builder.Calls[0].Model = "claude-y"
	sub := fact.Facts{
		Sessions: []fact.Session{{ID: "agent-9", Kind: fact.Subagent, Parent: "hub-1", Project: "/work/acme", Agent: "hub", StartedAt: t0}},
		Calls:    []fact.Call{{ID: "sub-c1", Session: "agent-9", Seq: 1, At: t0.Add(30 * time.Second), Model: "claude-x", In: 1000, Out: 7}},
	}
	events := fact.Facts{Events: []fact.Event{
		{Session: "hub-1", Kind: "SessionStart", At: t0, Offset: 0},
		{Session: "hub-1", Kind: "Stop", At: t0.Add(time.Minute), Offset: 40},
		{Session: "hub-1", Kind: "Notification", Detail: "permission", At: t0.Add(time.Minute), Offset: 80}, // the same millisecond, later in the file
		{Session: "b-1", Kind: "SessionStart", At: t0.Add(time.Hour), Offset: 120},
	}}
	var ids []FileID
	if _, err := x.Round(ctx, Budget{}, func(tx Tx) error {
		for i, f := range []fact.Facts{hub, builder, sub, events} {
			p := filepath.Join(folder, string(rune('a'+i))+".jsonl")
			id := file(t, p, []byte(strings.Repeat("x", 100*(i+1))))
			id.Kind = map[int]string{3: Spool}[i]
			ids = append(ids, id)
			if err := tx.Advance(id, p, Position{}, id.Size, nil, f); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return x, dir, ids
}

// Usage answers the history's shape, one row per bucket and model,
// folds subagents into their parent when asked, and gives no cost while a
// call has no price.
//
// What it costs when this fails: the history and skein usage report
// tokens nobody spent, or a cost as if unpriced calls were free.
func TestUsageIsTheHistorysShape(t *testing.T) {
	t.Parallel()
	x, dir, ids := twoAgents(t)
	r := x.Read()
	res, err := r.Usage(ctx, UsageQuery{Project: "/work/acme", From: t0, To: t0.Add(2 * time.Hour), Bucket: time.Hour, By: []Dim{DimModel}, Files: ids})
	if err != nil {
		t.Fatal(err)
	}
	type key struct {
		bucket time.Time
		model  string
	}
	got := map[key]Usage{}
	for _, u := range res.Rows {
		got[key{u.Bucket, u.Model}] = u
	}
	first := got[key{t0, "claude-x"}]
	if first.Calls != 121 || first.Actions != 120 || first.In != 120*10+1000 || first.Cache5m != 120*5 || first.Cache1h != 120 {
		t.Errorf("the first hour: %+v", first)
	}
	if p := got[key{t0, ""}]; p.Prompts != 1 {
		t.Errorf("the first hour's prompts: %+v", p)
	}
	if y := got[key{t0.Add(time.Hour), "claude-y"}]; y.Calls != 1 {
		t.Errorf("the second hour's other model: %+v", y)
	}
	if first.Cost != nil || first.Unpriced != 121 {
		t.Errorf("an unpriced group has a cost: %v, %d unpriced", first.Cost, first.Unpriced)
	}
	if c := res.Covered; c.Sources != 4 || c.Behind != 0 || c.Unindexed != 0 || c.Oldest.IsZero() {
		t.Errorf("coverage: %+v", c)
	}

	db := raw(t, dir)
	if _, err := db.ExecContext(ctx, `INSERT INTO prices (model, from_day, per_mtok_in, per_mtok_out, per_mtok_cache_read, per_mtok_cache_5m, per_mtok_cache_1h)
		VALUES ('claude-x', '2026-01-01', 1, 2, 0.5, 1.25, 2)`); err != nil {
		t.Fatal(err)
	}
	res, err = r.Usage(ctx, UsageQuery{Session: "hub-1", By: []Dim{DimSession}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Rows) != 1 || res.Rows[0].Cost == nil || *res.Rows[0].Cost <= 0 {
		t.Fatalf("a priced session: %+v", res.Rows)
	}

	res, err = r.Usage(ctx, UsageQuery{Agent: "hub", By: []Dim{DimSession}, Subagents: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Rows) != 1 || res.Rows[0].Session != "hub-1" || res.Rows[0].Calls != 121 {
		t.Errorf("the subagent folded into its parent: %+v", res.Rows)
	}

	for _, q := range []UsageQuery{{Ticket: "acme/skein#1"}, {By: []Dim{DimTool}}} {
		if _, err := r.Usage(ctx, q); !errors.Is(err, ErrNotBuilt) {
			t.Errorf("%+v: %v", q, err)
		}
	}
}

// Each session's last hook event, one even when two share a
// millisecond: the later line wins. Asked for some kinds, it is the last
// of those, and says whether one of the after kinds came later (a
// tool call after a wait is the wait answered).
func TestLatestIsOneEventPerSessionEvenAtOneMillisecond(t *testing.T) {
	t.Parallel()
	x, _, _ := twoAgents(t)
	got, err := x.Read().Latest(ctx, LatestQuery{Sessions: []string{"hub-1", "b-1", "nobody"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got["hub-1"].Kind != "Notification" || got["hub-1"].Detail != "permission" || got["hub-1"].After || got["b-1"].Kind != "SessionStart" {
		t.Errorf("latest: %+v", got)
	}
	got, err = x.Read().Latest(ctx, LatestQuery{Sessions: []string{"hub-1"}, Kinds: []string{"SessionStart", "Stop"}, After: []string{"Notification"}})
	if err != nil || got["hub-1"].Kind != "Stop" || !got["hub-1"].After {
		t.Errorf("latest of two kinds: %+v, %v", got, err)
	}
	got, err = x.Read().Latest(ctx, LatestQuery{Sessions: []string{"hub-1"}, Kinds: []string{"Notification"}, After: []string{"Stop"}})
	if err != nil || got["hub-1"].Kind != "Notification" || got["hub-1"].After {
		t.Errorf("an event at the same millisecond but earlier in the file is not after: %+v, %v", got, err)
	}
	ev, err := x.Read().Events(ctx, EventQuery{Session: "hub-1", Limit: 2})
	if err != nil || len(ev) != 2 || ev[0].Kind != "Notification" {
		t.Errorf("events: %+v, %v", ev, err)
	}
	if ev, err := x.Read().Events(ctx, EventQuery{From: t0.Add(30 * time.Minute)}); err != nil || len(ev) != 1 {
		t.Errorf("events since: %+v, %v", ev, err)
	}
}

// status's context comes from Sessions, the agent route's tool calls
// from Actions, and doctor's trace from Explain.
func TestSessionsActionsAndExplainReadWhatWasWritten(t *testing.T) {
	t.Parallel()
	x, _, _ := twoAgents(t)
	r := x.Read()
	ss, err := r.Sessions(ctx, SessionQuery{Agent: "hub"})
	if err != nil {
		t.Fatal(err)
	}
	if len(ss) != 2 || ss[0].ID != "hub-1" || ss[0].Context != 10+12000+5+1 || ss[0].Model != "claude-x" || ss[1].Kind != fact.Subagent {
		t.Errorf("sessions: %+v", ss)
	}
	if ss, err := r.Sessions(ctx, SessionQuery{IDs: []string{"b-1"}}); err != nil || len(ss) != 1 || ss[0].Agent != "builder-2" {
		t.Errorf("by id: %+v, %v", ss, err)
	}
	as, err := r.Actions(ctx, ActionQuery{Session: "hub-1", From: t0, To: t0.Add(10 * time.Second), Limit: 3})
	if err != nil || len(as) != 3 || as[0].ID != "hub-1-c9-a" || as[0].OK == nil || !*as[0].OK || *as[0].ResultBytes != 40 {
		t.Errorf("actions: %+v, %v", as, err)
	}
	tr, err := r.Explain(ctx, Ref{Table: "calls", Key: "hub-1-c3"})
	if err != nil || tr.Offset != 300 || tr.Machine != "box" || !strings.HasSuffix(tr.Path, "a.jsonl") {
		t.Errorf("explain: %+v, %v", tr, err)
	}
	if _, err := r.Explain(ctx, Ref{Table: "events", Key: "x"}); !errors.Is(err, ErrNotBuilt) {
		t.Errorf("explaining an event: %v", err)
	}
}

// Lag says how far behind the files the index is: grown, never read,
// and gone, among the sources of the kinds asked about: a spool, the
// ledger or a run log is no transcript gone.
func TestLagCountsWhatGrewWhatWasNeverReadAndWhatWent(t *testing.T) {
	t.Parallel()
	x, _, ids := twoAgents(t)
	grown := ids[0]
	grown.Size += 50
	other := file(t, filepath.Join(t.TempDir(), "new.jsonl"), []byte("abc"))
	l, err := x.Read().Lag(ctx, []FileID{grown, ids[1], other})
	if err != nil {
		t.Fatal(err)
	}
	if l.Sources != 3 || l.Behind != 1 || l.BehindBytes != 50 || l.Unindexed != 1 || l.UnindexedBytes != 3 || l.Gone != 1 || l.LastRead.IsZero() {
		t.Errorf("lag: %+v", l)
	}
	if l, err := x.Read().Lag(ctx, ids); err != nil || l.Sources != 4 || l.Gone != 0 {
		t.Errorf("asked about the spool too: %+v, %v", l, err)
	}
}

// The change counter moves on a write, and only then.
func TestVersionMovesOnlyOnAWrite(t *testing.T) {
	t.Parallel()
	x, _, _ := twoAgents(t)
	r := x.Read()
	a, err := r.Version(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := r.Version(ctx); b != a {
		t.Errorf("no write, and the counter moved: %d to %d", a, b)
	}
	p := filepath.Join(t.TempDir(), "z.jsonl")
	id := file(t, p, []byte("z"))
	advance(t, x, id, p, Position{}, 1, nil, fact.Facts{})
	if c, _ := r.Version(ctx); c == a {
		t.Error("a write, and the counter did not move")
	}
}

// A state folder whose path holds a '#' or a '?' opens: SQLite reads the
// file's name as a URI.
func TestAFolderWithAHashOrAQuestionMarkOpens(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "a#b?c%d")
	x := open(t, dir)
	if _, err := x.Read().Sessions(ctx, SessionQuery{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, File)); err != nil {
		t.Error(err)
	}
}

// Every read is bounded by Options.ReadTimeout, and a
// read past it is a deadline, never a wait, that says what it waited on,
// not a bare deadline. Here every read connection is held, so the read waits on the
// pool and says so, with the pool as it found it.
//
// What it costs when this fails: a read that stalls under load is
// "context deadline exceeded" and nothing more, and the stall goes unnamed.
func TestAReadPastItsDeadlineSaysWhatItWaitedOn(t *testing.T) {
	t.Parallel()
	o := opts()
	o.ReadTimeout = time.Millisecond
	x, err := Open(ctx, t.TempDir(), o)
	if err != nil {
		t.Fatal(err)
	}
	defer x.Close()
	if err := x.ensure(ctx, false); err != nil {
		t.Fatal(err)
	}
	held, err := x.r.Conn(ctx) // the one read connection Version does not hold
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = held.Close() }()
	_, _, err = x.Read().Resume(ctx, FileID{Dev: 1, Ino: 2})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("a read with every connection held: %v, want a deadline", err)
	}
	for _, want := range []string{"1ms deadline passed", "opening the index before it began", "waiting for one of 2 read connections, 2 in use", "none came"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the deadline says %q, want it to say %q", err, want)
		}
	}
}
