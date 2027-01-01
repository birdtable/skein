//go:build cgo

package store

import (
	"bytes"
	"context"
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	transcriptfact "github.com/birdtable/skein/internal/kernel/fact"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A question is one of spec.DatabaseReads with what a caller of it really asks:
// two callers who ask different things are two questions of one read.
type question struct {
	read string // the name in spec.DatabaseReads
	by   string // who asks it, and of what
	// whole is why the question must read the whole of a history, and by names
	// who asks it: it is let through. "" for every other.
	whole string
	// grows is why a question that need not read more as the history grows still
	// does: once it stops it leaves this list. Not for a new question, which is
	// to be written so that it does not grow.
	grows string
	// most are the rows a question let through may read of the long history,
	// past which it is red again; 0 where it reads all there is.
	most int64
	// slack are the rows one statement may read over the long history past what
	// every statement may: what a join's filter, which guesses, lets through of
	// a table as long as the history.
	slack int64
	// unseen is why no table's row is read for the answer, "" where one is.
	unseen string
	ask    func(ctx context.Context, g grown) (any, error)
}

const day = 24 * time.Hour

// No question reads more rows as the history behind it grows. Each is asked of
// a fleet and a machine with a short history and of one ten times as long, and
// what counts is the rows its scans gave out, as DuckDB's own profile of each
// statement counts them, and no time.
//
// What it costs when this fails: a command and the Engine's loop slow down a
// little every day, on a fleet that has run for months and on no test's.
//
// What it does not see: a scan that looks at a whole column and gives few rows
// of it out is counted by the few, and what Go reads past the database, not at
// all.
func TestNoQuestionReadsMoreAsTheHistoryGrows(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC().Truncate(time.Second)
	short, long := grow(t, shortHistory, now), grow(t, longHistory, now)
	for _, q := range questions() {
		name := q.read + ", " + q.by
		few, err := givenOut(t.Context(), short, q)
		if err != nil {
			t.Errorf("%s, over the short history: %v", name, err)
			continue
		}
		many, err := givenOut(t.Context(), long, q)
		if err != nil {
			t.Errorf("%s, over the long history: %v", name, err)
			continue
		}
		t.Logf("%8d %8d  %s", sum(few), sum(many), name)
		grown := ""
		for _, stmt := range slices.Sorted(maps.Keys(many)) {
			if m, f := many[stmt], few[stmt]; m > f+f/4+20+q.slack {
				grown += fmt.Sprintf("\n%d rows of the short history and %d of the long one, by %.300s", f, m, stmt)
			}
		}
		listed := q.whole != "" || q.grows != ""
		switch {
		case grown != "" && !listed:
			t.Errorf("%s reads more as the history grows:%s", name, grown)
		case grown == "" && listed:
			t.Errorf("%s is let through to read more as the history grows, and does not: take its reason away", name)
		case listed && (q.most > 0 || q.grows != "") && sum(many) > q.most:
			t.Errorf("%s reads %d rows of the long history, and may read %d:%s", name, sum(many), q.most, grown)
		}
	}
}

// sum is every statement's rows.
func sum(rows map[string]int64) (n int64) {
	for _, r := range rows {
		n += r
	}
	return n
}

// Every read skein-database answers is a question of the test above: a read
// added later with no row there is red here, by its name.
func TestEveryReadIsAskedOverALongHistory(t *testing.T) {
	t.Parallel()
	var asked []string
	for _, q := range questions() {
		asked = append(asked, q.read)
		if !slices.Contains(spec.DatabaseReads(), q.read) {
			t.Errorf("%s is no read of skein-database's", q.read)
		}
	}
	for _, name := range spec.DatabaseReads() {
		if !slices.Contains(asked, name) {
			t.Errorf("no question asks %s over a long history: add it to questions, as its callers ask it", name)
		}
	}
}

// givenOut is how many rows the scans of each of q's statements gave out of g,
// by the statement's text: one that grows is not hidden by one that reads more. An
// answer with nothing in it is an error: a question of rows the history does
// not hold reads none at any size, and would show nothing.
func givenOut(ctx context.Context, g grown, q question) (map[string]int64, error) {
	ran := &txLog{}
	got, err := q.ask(context.WithValue(ctx, txLogKey{}, ran), g)
	if err != nil {
		return nil, err
	}
	if v := reflect.ValueOf(got); !v.IsValid() || v.IsZero() || v.Kind() == reflect.Slice && v.Len() == 0 {
		return nil, fmt.Errorf("the answer is empty: %#v", got)
	}
	w := g.fleet
	if onMachine(q.read) {
		w = g.machine
	}
	rows := map[string]int64{}
	for _, s := range ran.stmts {
		if !s.query {
			continue
		}
		n, err := scanned(ctx, w, s)
		if err != nil {
			return nil, fmt.Errorf("%w, of the statement %.300s", err, s.q)
		}
		rows[strings.Join(strings.Fields(s.q), " ")] += n
	}
	if (sum(rows) == 0) != (q.unseen != "") {
		return nil, fmt.Errorf("%d rows read in %d statements: a question reads some row, or says in unseen why none", sum(rows), len(ran.stmts))
	}
	return rows, nil
}

// onMachine is whether the machine's database answers read.
func onMachine(read string) bool {
	return slices.Contains([]string{"AccountWindows", "DatabaseSizes", "FleetList", "JobPeaks", "JobRuns", "LastProof", "MachineEventSums", "Projects", "RoomHeld", "RunsOfEngine", "UpkeepSettings"}, read)
}

// An operator is one of a profiled plan, by the profile's own names.
type operator struct {
	Type     string     `json:"type"`
	Name     string     `json:"name"`
	Rows     int64      `json:"intermediate_rows"`
	Children []operator `json:"children"`
}

// given is the rows the scans of a table under o gave out.
func (o operator) given() int64 {
	var n int64
	if strings.Contains(o.Type+o.Name, "TABLE_SCAN") || strings.Contains(o.Type+o.Name, "SEQ_SCAN") {
		n = o.Rows
	}
	for _, c := range o.Children {
		n += c.given()
	}
	return n
}

// scanned runs s again under DuckDB's profile and is the rows its scans gave
// out.
func scanned(ctx context.Context, w *Writer, s recorded) (int64, error) {
	args := make([]any, len(s.args))
	for i, a := range s.args {
		args[i] = driver.NamedValue(a).Value
	}
	var key, plan string
	if err := w.s.db.QueryRowContext(ctx, `EXPLAIN (ANALYZE, FORMAT JSON) `+s.q, args...).Scan(&key, &plan); err != nil {
		return 0, fmt.Errorf("profile: %w", err)
	}
	var o struct {
		Plan []operator `json:"operator"`
	}
	if err := json.Unmarshal([]byte(plan), &o); err != nil {
		return 0, fmt.Errorf("read the profile: %w", err)
	}
	return operator{Children: o.Plan}.given(), nil
}

// lines is what ask writes, as an answer.
func lines(ask func(*bytes.Buffer) error) (any, error) {
	var b bytes.Buffer
	err := ask(&b)
	return b.Len(), err
}

// picked is a pick of box's ledger since, of actions, as an answer.
func picked(since time.Duration, actions ...string) func(context.Context, grown) (any, error) {
	return func(ctx context.Context, g grown) (any, error) {
		p := spec.LedgerPick{Actions: actions}
		if since > 0 {
			p.Since = g.now.Add(-since)
		}
		return lines(func(b *bytes.Buffer) error { return g.fleet.LedgerPicked(ctx, "box", p, b) })
	}
}

// hooksSince asks for each session's last hook event from since ago, as
// status's states are read.
func hooksSince(since time.Duration, sessions ...string) func(context.Context, grown) (any, error) {
	return func(ctx context.Context, g grown) (any, error) {
		return g.fleet.LastHooks(ctx, spec.LastHooksAsk{
			Project: "acme", Sessions: sessions, From: g.now.Add(-since), To: g.now,
			Kinds: []string{"session.start", "session.end", "turn.start", "turn.end", "turn.error", "attention"},
			After: []string{"tool.before", "tool.after", "tool.failed"}, Turns: []string{"session.start", "turn.start", "turn.end", "turn.error"},
		})
	}
}

// questions are the reads of skein-database as their callers ask them.
func questions() []question {
	return []question{
		{read: "AgentStates", by: "status", ask: func(ctx context.Context, g grown) (any, error) { return g.fleet.AgentStates(ctx, "acme") }},
		{read: "AgentsShown", by: "status", ask: func(ctx context.Context, g grown) (any, error) { return g.fleet.AgentsShown(ctx, "acme") }},
		{read: "AnchorState", by: "the Engine's loop, before it anchors", grows: "the newest anchor is found among them all, one an hour", most: 2_500, ask: func(ctx context.Context, g grown) (any, error) { return g.fleet.AnchorState(ctx, "box") }},
		{read: "Anchors", by: "the audit of the chain", whole: "each anchor is checked against the chain", ask: func(ctx context.Context, g grown) (any, error) { return g.fleet.Anchors(ctx, "box") }},
		{read: "AppLooked", by: "the app", ask: func(ctx context.Context, g grown) (any, error) { return g.fleet.AppLooked(ctx, "acme") }},
		{read: "Binding", by: "a hook", ask: func(ctx context.Context, g grown) (any, error) { return g.fleet.Binding(ctx, "acme", "builder-1") }},
		{read: "Bindings", by: "status", ask: func(ctx context.Context, g grown) (any, error) { return g.fleet.Bindings(ctx, "acme") }},
		{read: "Config", by: "an agent's start", ask: func(ctx context.Context, g grown) (any, error) {
			return g.fleet.Config(ctx, "acme", "builder-1", spec.ConfigEffective, "v1")
		}},
		{read: "DatabaseSchema", by: "doctor", ask: func(ctx context.Context, g grown) (any, error) { return g.fleet.DatabaseSchema(ctx) }},
		{read: "EventPage", by: "a day of every kind, for status", ask: func(ctx context.Context, g grown) (any, error) {
			got, _, err := g.fleet.EventPage(ctx, "acme", "", g.now.Add(-day), g.now, nil)
			return got, err
		}},
		{read: "EventPage", by: "a day of a kept kind, for today's refusals", ask: func(ctx context.Context, g grown) (any, error) {
			got, _, err := g.fleet.EventPage(ctx, "acme", "guard.decision", g.now.Add(-day), g.now, nil)
			return got, err
		}},
		{read: "EventsHeld", by: "a day of every kind, before the events after a cursor", ask: func(ctx context.Context, g grown) (any, error) {
			return g.fleet.EventsHeld(ctx, "acme", "", g.now.Add(-day), g.now, spec.EventCursor{At: g.now})
		}},
		{read: "EventsOfKind", by: "an hour of starts", ask: func(ctx context.Context, g grown) (any, error) {
			return g.fleet.EventsOfKind(ctx, "acme", "session.start", g.now.Add(-2*time.Hour), g.now)
		}},
		{read: "FactsHeld", by: "the feeder, of a transcript it goes on from", ask: func(ctx context.Context, g grown) (any, error) {
			held, _, err := g.fleet.FactsHeld(ctx, "acme", transcriptfact.FileID{Machine: "box", Dev: 1, Ino: 101, Size: 100}, spec.FactRead{Format: 1, Steps: 50, Messages: 50})
			return held.Past.Minutes, err
		}},
		{read: "FactsHeld", by: "the feeder, of where the record holds a file", ask: func(ctx context.Context, g grown) (any, error) {
			_, ok, err := g.fleet.FactsHeld(ctx, "acme", transcriptfact.FileID{Machine: "box", Dev: 1, Ino: 101, Size: 100}, spec.FactRead{Format: 1}.WhereOnly())
			return ok, err
		}},
		{read: "FleetHeldNotes", by: "status", ask: func(ctx context.Context, g grown) (any, error) { return g.fleet.FleetHeldNotes(ctx, "acme", "box") }},
		{read: "Head", by: "a ledger line's append", ask: func(ctx context.Context, g grown) (any, error) { return g.fleet.Head(ctx, "box") }},
		{read: "HeldNotes", by: "an agent's hook", ask: func(ctx context.Context, g grown) (any, error) {
			return g.fleet.HeldNotes(ctx, "acme", "box", "builder-1")
		}},
		{read: "HeldStarts", by: "the loop", ask: func(ctx context.Context, g grown) (any, error) { return g.fleet.HeldStarts(ctx, "acme", "box") }},
		{read: "Holds", by: "status", ask: func(ctx context.Context, g grown) (any, error) { return g.fleet.Holds(ctx, "acme") }},
		{read: "HostTimers", by: "the loop", ask: func(ctx context.Context, g grown) (any, error) { return g.fleet.HostTimers(ctx, "acme", "box") }},
		{read: "Instance", by: "an instance's start", ask: func(ctx context.Context, g grown) (any, error) {
			got, _, err := g.fleet.Instance(ctx, "acme", "scout-1")
			return got, err
		}},
		{read: "Instances", by: "a round of the loop", grows: "every instance a fleet ever had is answered, for the one a round asks by name", most: 2_100, ask: func(ctx context.Context, g grown) (any, error) { return g.fleet.Instances(ctx, "acme") }},
		{read: "Jobs", by: "doctor", unseen: "the writer's own jobs, kept in memory", ask: func(_ context.Context, g grown) (any, error) {
			return len(g.fleet.Jobs()) + 1, nil
		}},
		{read: "LastGiven", by: "the loop", ask: func(ctx context.Context, g grown) (any, error) { return g.fleet.LastGiven(ctx, "acme") }},
		{read: "LastHooks", by: "status, a day of every session", ask: hooksSince(day)},
		{read: "LastHooks", by: "one session's, past what is kept in memory", ask: func(ctx context.Context, g grown) (any, error) {
			return hooksSince(9*day, fmt.Sprintf("s%d", (g.days-9)*20+1))(ctx, g)
		}},
		{read: "Launch", by: "a stop", ask: func(ctx context.Context, g grown) (any, error) {
			got, _, err := g.fleet.Launch(ctx, "acme", "builder-1")
			return got, err
		}},
		{read: "Launches", by: "status", ask: func(ctx context.Context, g grown) (any, error) { return g.fleet.Launches(ctx, "acme") }},
		{read: "LedgerAfter", by: "the Engine, of the lines after the last it holds", slack: 400, ask: func(ctx context.Context, g grown) (any, error) {
			head, err := g.fleet.Head(ctx, "box")
			if err != nil {
				return nil, err
			}
			return lines(func(b *bytes.Buffer) error { return g.fleet.LedgerAfter(ctx, "box", head.Seq-100, b) })
		}},
		{read: "LedgerLines", by: "the audit of the chain and an export", whole: "a chain is read from its first line", ask: func(ctx context.Context, g grown) (any, error) {
			return lines(func(b *bytes.Buffer) error { return g.fleet.LedgerLines(ctx, "box", b) })
		}},
		{read: "LedgerPicked", by: "an hour of every action, for the loop", ask: picked(time.Hour)},
		{read: "LedgerPicked", by: "a day of two actions, for the app", ask: picked(day, "started", "refused")},
		{read: "LedgerPicked", by: "one action of any time, for the app and a notice", whole: "every line of the action is the answer: a decision answers a question of any age", most: 3_200, ask: picked(0, "decision")},
		{read: "NoteNeeded", by: "the sweep, of a note's file", ask: func(ctx context.Context, g grown) (any, error) {
			return g.fleet.NoteNeeded(ctx, "/notes/", g.now.Add(-7*day))
		}},
		{read: "OpenNotices", by: "the loop", ask: func(ctx context.Context, g grown) (any, error) { return g.fleet.OpenNotices(ctx, "acme") }},
		{read: "Probes", by: "the loop", ask: func(ctx context.Context, g grown) (any, error) { return g.fleet.Probes(ctx, "acme") }},
		{read: "Query", by: "a page of facts", grows: "a page is cut from every fact after its cursor; no command asks it", most: 5_200, ask: func(ctx context.Context, g grown) (any, error) {
			got, err := g.fleet.Query(ctx, spec.ViewFacts, nil, spec.Page{Limit: 100})
			return got.Rows, err
		}},
		{read: "Queued", by: "the loop", ask: func(ctx context.Context, g grown) (any, error) { return g.fleet.Queued(ctx, "acme") }},
		{read: "Report", by: "the morning report, a day", grows: "a day's calls are joined to every session", most: 7_500, ask: func(ctx context.Context, g grown) (any, error) {
			return g.fleet.Report(ctx, spec.ReportAsk{Project: "acme", From: g.now.Add(-day), To: g.now})
		}},
		{read: "StartedConfig", by: "an agent's start", ask: func(ctx context.Context, g grown) (any, error) {
			return g.fleet.StartedConfig(ctx, "acme", "builder-1")
		}},
		{read: "StartedConfigs", by: "status", ask: func(ctx context.Context, g grown) (any, error) { return g.fleet.StartedConfigs(ctx, "acme") }},
		{read: "Usage", by: "skein usage, a day and a week", grows: "a call's item is found among every session, work row and ended ticket", most: 33_500, ask: func(ctx context.Context, g grown) (any, error) {
			got, err := g.fleet.Usage(ctx, spec.UsageAsk{Project: "acme", Day: g.now.Add(-day), Week: g.now.Add(-7 * day), To: g.now})
			return got.Items, err
		}},
		{read: "Waits", by: "the loop", ask: func(ctx context.Context, g grown) (any, error) { return g.fleet.Waits(ctx, "acme") }},

		{read: "AccountWindows", by: "a start's guard", ask: func(ctx context.Context, g grown) (any, error) { return g.machine.AccountWindows(ctx, "box") }},
		{read: "DatabaseSizes", by: "doctor, a week", ask: func(ctx context.Context, g grown) (any, error) {
			return g.machine.DatabaseSizes(ctx, "box", g.now.Add(-7*day))
		}},
		{read: "FleetList", by: "the Engine's start", ask: func(ctx context.Context, g grown) (any, error) { return g.machine.FleetList().Read(ctx) }},
		{read: "JobRuns", by: "skein job history, a week", whole: "a person asks for every run of the week", ask: func(ctx context.Context, g grown) (any, error) {
			return g.machine.JobRuns(ctx, spec.JobRunsAsk{Machine: "box", Since: g.now.Add(-7 * day)})
		}},
		{read: "JobPeaks", by: "skein job as it starts, a week", whole: "a job's last runs may be a week old, so the week is scanned for them; one row a job comes back", most: 40_000, ask: func(ctx context.Context, g grown) (any, error) {
			return g.machine.JobPeaks(ctx, spec.JobPeaksAsk{Machine: "box", Since: g.now.Add(-7 * day), Runs: 5})
		}},
		{read: "LastProof", by: "a push, of its tree", ask: func(ctx context.Context, g grown) (any, error) {
			_, ok, err := g.machine.LastProof(ctx, spec.JobProofAsk{Machine: "box", Tier: "push", Tree: fmt.Sprintf("t%07d", g.jobs-5), Since: g.now.Add(-3 * day)})
			return ok, err
		}},
		{read: "MachineEventSums", by: "doctor, a day's calls", ask: func(ctx context.Context, g grown) (any, error) {
			return g.machine.MachineEventSums(ctx, spec.EdgeKindPrefix, g.now.Add(-day), g.now)
		}},
		{read: "Projects", by: "every command", ask: func(ctx context.Context, g grown) (any, error) { return g.machine.Projects(ctx) }},
		{read: "RoomHeld", by: "a start's guard", ask: func(ctx context.Context, g grown) (any, error) { return g.machine.RoomHeld(ctx, "box") }},
		{read: "RunsOfEngine", by: "the Engine's start", grows: "every run is answered for the last two; two a day", most: 250, ask: func(ctx context.Context, g grown) (any, error) { return g.machine.RunsOfEngine(ctx, "box") }},
		{read: "UpkeepSettings", by: "the sweep", ask: func(ctx context.Context, g grown) (any, error) { return g.machine.UpkeepSettings(ctx) }},
	}
}
