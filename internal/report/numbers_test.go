package report

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// in is a session's event at t: e's, with the session named.
func in(t time.Time, agent, session, kind string, data map[string]any) spec.SpoolEvent {
	ev := e(t, agent, kind, data)
	ev.Session = session
	return ev
}

// numbersOf is the night in numbers over agents and events, with the
// roster's flags at 2 restarts and 2 failed turns.
func numbersOf(agents []Agent, events ...spec.SpoolEvent) Report {
	return Build(Inputs{Project: "acme", Since: since, Now: now, Agents: agents, Events: spec.SpoolRead{Events: events},
		Flags: func() (int, int) { return 2, 2 }})
}

func ints(c Counts) []*int { return []*int{c.Restarts, c.LimitsHit, c.FailedTurns, c.RuntimeMinutes} }

// The night in numbers counts each agent's restarts, the turns that failed
// at the limit and the others, and the minutes its sessions ran in the
// span, and the fleet's sums; a count at the roster's flag is flagged.
//
// What it costs when this fails: a restarting or failing agent reads as a
// quiet night, and the operator learns of it from the bill.
func TestTheNightInNumbersCountsEachAgentAndTheFleet(t *testing.T) {
	t.Parallel()
	r := numbersOf([]Agent{{Name: "hub", State: contract.Idle}, {Name: "builder-2", State: contract.Working}},
		// hub: three starts, a compact between, so two restarts; two
		// sessions that ended, 60 and 90 minutes.
		in(at(0, 0), "hub", "s1", spec.SpoolSessionStart, map[string]any{"source": "startup"}),
		in(at(0, 30), "hub", "s1", spec.SpoolSessionStart, map[string]any{"source": "compact"}),
		in(at(0, 40), "hub", "s1", spec.SpoolTurnError, map[string]any{"error": RateLimit}),
		in(at(1, 0), "hub", "s1", spec.SpoolSessionEnd, nil),
		in(at(2, 0), "hub", "s2", spec.SpoolSessionStart, map[string]any{"source": "resume"}),
		in(at(2, 10), "hub", "s2", spec.SpoolTurnError, map[string]any{"error": "server_error"}),
		in(at(2, 20), "hub", "s2", spec.SpoolTurnError, map[string]any{"error": "server_error"}),
		in(at(3, 30), "hub", "s2", spec.SpoolSessionEnd, nil),
		in(at(4, 0), "hub", "s3", spec.SpoolSessionStart, map[string]any{"source": "startup"}),
		in(at(4, 30), "hub", "s3", spec.SpoolSessionEnd, nil),
		// builder-2: running since before the span, its session's events
		// only: it ran the whole span.
		in(at(5, 0), "builder-2", "s9", spec.SpoolTurnStart, nil),
	)
	want := map[string][]int{
		"hub":       {2, 1, 2, 60 + 90 + 30},
		"builder-2": {0, 0, 0, int(now.Sub(since) / time.Minute)},
	}
	for _, a := range r.Numbers.Agents {
		var got []int
		for _, n := range ints(a.Counts) {
			if n == nil {
				t.Fatalf("%s: a count is unread: %+v", a.Agent, a.Counts)
			}
			got = append(got, *n)
		}
		if !slices.Equal(got, want[a.Agent]) {
			t.Errorf("%s counts %v, want %v", a.Agent, got, want[a.Agent])
		}
	}
	fleet := []int{2, 1, 2, 180 + int(now.Sub(since)/time.Minute)}
	for i, n := range ints(r.Numbers.Fleet) {
		if n == nil || *n != fleet[i] {
			t.Errorf("the fleet's count %d is %v, want %d", i, n, fleet[i])
		}
	}
	if hub := r.Numbers.Agents[0]; len(hub.Flagged) != 2 || len(r.Numbers.Agents[1].Flagged) != 0 {
		t.Errorf("flagged %v and %v, want hub's restarts and failed turns alone", hub.Flagged, r.Numbers.Agents[1].Flagged)
	}
	md := Markdown(r)
	for _, w := range []string{"## The night in numbers", "| hub | 2 | 1 | 2 | 3h00m |", "- hub: 2 restarts, the flag is 2", "- hub: 2 failed turns, the flag is 2"} {
		if !strings.Contains(md, w) {
			t.Errorf("lacks %q:\n%s", w, md)
		}
	}
}

// With the span's events unread, every count is unread, the agents' and
// the fleet's, and the section says so: never 0, and nothing flagged.
//
// What it costs when this fails: a stopped Engine reads as a night where
// nothing restarted and nothing failed.
func TestTheNightInNumbersIsUnreadWithoutTheEvents(t *testing.T) {
	t.Parallel()
	for name, read := range map[string]spec.SpoolRead{
		"not read":     {},
		"read in part": {Unread: []string{"skein-engine's events: from 03:00, not read"}},
	} {
		in := Inputs{Project: "acme", Since: since, Now: now, Agents: []Agent{{Name: "hub", State: contract.Idle}}, Events: read, Flags: func() (int, int) { return 1, 1 }}
		if name == "not read" {
			in.EventsErr = "skein-engine did not answer"
		}
		r := Build(in)
		for _, c := range []Counts{r.Numbers.Agents[0].Counts, r.Numbers.Fleet} {
			for _, n := range ints(c) {
				if n != nil {
					t.Errorf("%s: a count is %d, want unread: %+v", name, *n, c)
				}
			}
		}
		if len(r.Numbers.Agents[0].Flagged) != 0 {
			t.Errorf("%s: flagged %v", name, r.Numbers.Agents[0].Flagged)
		}
		if md := Markdown(r); !strings.Contains(md, "| hub | unread | unread | unread | unread |") || !strings.Contains(md, "| fleet | unread | unread | unread | unread |") {
			t.Errorf("%s: the section does not say unread:\n%s", name, md)
		}
	}
}

// A session whose end the events do not hold runs still only when it is the
// agent's latest and the agent runs: otherwise its runtime, and the
// fleet's, is unread.
//
// What it costs when this fails: an agent whose end event was lost reads
// as having run until the report, or not at all.
func TestARuntimeWithNoEndIsUnreadUnlessItsSessionRuns(t *testing.T) {
	t.Parallel()
	start := in(at(6, 0), "hub", "s1", spec.SpoolSessionStart, map[string]any{"source": "startup"})
	if n := numbersOf([]Agent{{Name: "hub", State: contract.Working}}, start).Numbers.Agents[0].RuntimeMinutes; n == nil || *n != 90 {
		t.Errorf("a running session's runtime is %v, want 90", n)
	}
	r := numbersOf([]Agent{{Name: "hub", State: contract.Exited}}, start)
	if n := r.Numbers.Agents[0].RuntimeMinutes; n != nil {
		t.Errorf("a stopped agent's session with no end ran %d, want unread", *n)
	}
	if r.Numbers.Fleet.RuntimeMinutes != nil || r.Numbers.Fleet.Restarts == nil {
		t.Errorf("the fleet's runtime is %v, want unread with the other counts read: %+v", r.Numbers.Fleet.RuntimeMinutes, r.Numbers.Fleet)
	}
	if n := numbersOf([]Agent{{Name: "hub", State: contract.Exited}}).Numbers.Agents[0].RuntimeMinutes; n == nil || *n != 0 {
		t.Errorf("a stopped agent with no session ran %v, want 0", n)
	}
}

// The night's tokens by kind are each agent's from the Engine's rows, with
// the calls' model and effort, and the fleet's sums by kind, model and
// effort: an agent with no row spent none, and an unread input share is
// said beside the input, never folded into it.
//
// What it costs when this fails: a night spent on one model at high effort
// reads as the same spend as a night on another, and the operator cannot
// tell which kind of work the bill paid for.
func TestTheNightInNumbersCountsTokensByKindModelAndEffort(t *testing.T) {
	t.Parallel()
	in := Inputs{Project: "acme", Since: since, Now: now,
		Agents: []Agent{{Name: "hub", State: contract.Idle}, {Name: "builder-2", State: contract.Working}, {Name: "e2e", State: contract.Exited}},
		Spans: map[string]spec.ReportAgent{
			"hub": {Agent: "hub", Kinds: []spec.ReportKind{{Kind: "reply", Model: "m-a", Effort: "high", Actions: 3, Out: 22, In: 40.4, InUnread: 1}}},
			"builder-2": {Agent: "builder-2", Kinds: []spec.ReportKind{
				{Kind: "reply", Model: "m-a", Effort: "high", Actions: 6, Out: 107, In: 556},
				{Kind: "unclassed", Tool: "Read", Model: "m-b", Actions: 1, Out: 30, In: 130},
			}},
		}}
	r := Build(in)
	want := map[string][]KindTokens{
		"hub":       {{Kind: "reply", Model: "m-a", Effort: "high", Actions: 3, Out: 22, In: 40, InUnread: 1}},
		"builder-2": {{Kind: "reply", Model: "m-a", Effort: "high", Actions: 6, Out: 107, In: 556}, {Kind: "unclassed", Tool: "Read", Model: "m-b", Actions: 1, Out: 30, In: 130}},
		"e2e":       {},
	}
	for _, a := range r.Numbers.Agents {
		if !slices.Equal(a.Kinds, want[a.Agent]) || a.Kinds == nil {
			t.Errorf("%s's kinds %+v, want %+v", a.Agent, a.Kinds, want[a.Agent])
		}
	}
	fleet := []KindTokens{{Kind: "reply", Model: "m-a", Effort: "high", Actions: 9, Out: 129, In: 596, InUnread: 1}, {Kind: "unclassed", Tool: "Read", Model: "m-b", Actions: 1, Out: 30, In: 130}}
	if !slices.Equal(r.Numbers.Fleet.Kinds, fleet) {
		t.Errorf("the fleet's kinds %+v, want %+v", r.Numbers.Fleet.Kinds, fleet)
	}
	md := Markdown(r)
	for _, w := range []string{"| agent | kind | model | effort | actions | output | input |", "| hub | reply | m-a | high | 3 | 22 | 40, 1 unread |",
		"| builder-2 | unclassed (Read) | m-b | unread | 1 | 30 | 130 |", "| fleet | reply | m-a | high | 9 | 129 | 596, 1 unread |"} {
		if !strings.Contains(md, w) {
			t.Errorf("lacks %q:\n%s", w, md)
		}
	}
	if none := Build(Inputs{Project: "acme", Since: since, Now: now, Agents: in.Agents[:1], Spans: map[string]spec.ReportAgent{}}); !strings.Contains(Markdown(none), "- tokens by kind: none in the span") {
		t.Errorf("rows read with none for the fleet do not say none:\n%s", Markdown(none))
	}
}

// With the Engine's rows unread, each agent's tokens by kind and the
// fleet's are unread, and the section says so, never an empty table.
//
// What it costs when this fails: an Engine that did not answer reads as a
// night that spent no tokens.
func TestTheNightsTokensByKindAreUnreadWithoutTheRows(t *testing.T) {
	t.Parallel()
	r := Build(Inputs{Project: "acme", Since: since, Now: now, Agents: []Agent{{Name: "hub", State: contract.Idle}}, SpansErr: "skein-engine is not up"})
	if r.Numbers.Agents[0].Kinds != nil || r.Numbers.Fleet.Kinds != nil {
		t.Errorf("kinds read as %+v and %+v, want unread", r.Numbers.Agents[0].Kinds, r.Numbers.Fleet.Kinds)
	}
	if md := Markdown(r); !strings.Contains(md, "- tokens by kind: unread") || strings.Contains(md, "| agent | kind |") {
		t.Errorf("the section does not say the kinds are unread:\n%s", md)
	}
}

// Each database's size at the night's start is the last measured at or
// before it, and at its end the last measured by the report: a database
// first measured inside the night has no start, and a measure that could not
// read the size is unread, never 0.
//
// What it costs when this fails: a store that grew by gigabytes overnight
// reads as unchanged, or a size never measured reads as an empty database.
func TestTheNightInNumbersShowsTheDatabasesAtItsStartAndEnd(t *testing.T) {
	t.Parallel()
	size := func(db string, at time.Time, n int64, unread string) spec.DatabaseSize {
		return spec.DatabaseSize{Machine: "box", Database: db, Day: spec.SizeDay(at), MeasuredAt: at, Bytes: n, Unread: unread}
	}
	r := Build(Inputs{Project: "acme", Since: since, Now: now, Sizes: []spec.DatabaseSize{
		size("fleet-acme", since.Add(-20*time.Hour), 1<<20, ""),
		size("fleet-acme", since.Add(-time.Hour), 2<<20, ""),
		size("fleet-acme", at(6, 0), 5<<20, ""),
		size("machine", at(1, 0), 1<<10, ""),
		size("machine", now.Add(time.Hour), 9<<10, ""),
		size("fleet-other", since.Add(-time.Hour), 0, "the file could not be read"),
		size("fleet-other", at(2, 0), 3<<20, ""),
	}})
	want := map[string][2]*int64{
		"fleet-acme":  {new(int64(2 << 20)), new(int64(5 << 20))},
		"fleet-other": {nil, new(int64(3 << 20))},
		"machine":     {nil, new(int64(1 << 10))},
	}
	if len(r.Numbers.Sizes) != len(want) {
		t.Fatalf("sizes %+v, want %d databases", r.Numbers.Sizes, len(want))
	}
	eq := func(a, b *int64) bool { return (a == nil) == (b == nil) && (a == nil || *a == *b) }
	for _, s := range r.Numbers.Sizes {
		w := want[s.Database]
		if !eq(s.Start, w[0]) || !eq(s.End, w[1]) {
			t.Errorf("%s: start %v end %v, want %v %v", s.Database, s.Start, s.End, w[0], w[1])
		}
	}
	md := Markdown(r)
	for _, w := range []string{"- fleet-acme: 2.0 MiB at the night's start, 5.0 MiB at its end", "- fleet-other: unread at the night's start, 3.0 MiB at its end", "- machine: unread at the night's start, 1.0 KiB at its end"} {
		if !strings.Contains(md, w) {
			t.Errorf("lacks %q:\n%s", w, md)
		}
	}
	if md := Markdown(Build(Inputs{Project: "acme", Since: since, Now: now, Sizes: []spec.DatabaseSize{}})); !strings.Contains(md, "- databases at the night's start and end: none measured") {
		t.Errorf("sizes read with none do not say none:\n%s", md)
	}
}

// With the sizes unread, the section says so and shows no database.
//
// What it costs when this fails: an Engine that did not answer reads as a
// machine with no databases, or with databases that did not grow.
func TestTheNightsDatabasesAreUnreadWithoutTheSizes(t *testing.T) {
	t.Parallel()
	r := Build(Inputs{Project: "acme", Since: since, Now: now, SizesErr: "no skein-engine is reached from here"})
	if r.Numbers.Sizes != nil {
		t.Errorf("sizes read as %+v, want unread", r.Numbers.Sizes)
	}
	if md := Markdown(r); !strings.Contains(md, "- databases at the night's start and end: unread") {
		t.Errorf("the section does not say the sizes are unread:\n%s", md)
	}
}

// The night says the runtime's version as its adapter reports it, and
// unread where it could not, never a version guessed.
//
// What it costs when this fails: a night that went wrong after the runtime
// updated reads the same as any other, and the update is never suspected.
func TestTheNightInNumbersSaysTheRuntimeVersion(t *testing.T) {
	t.Parallel()
	r := Build(Inputs{Project: "acme", Since: since, Now: now, Runtime: "2.1.400"})
	if r.Numbers.Runtime == nil || *r.Numbers.Runtime != "2.1.400" || !strings.Contains(Markdown(r), "- runtime version: 2.1.400") {
		t.Errorf("the runtime reads as %v:\n%s", r.Numbers.Runtime, Markdown(r))
	}
	u := Build(Inputs{Project: "acme", Since: since, Now: now, RuntimeErr: "claude: not found"})
	if u.Numbers.Runtime != nil || !strings.Contains(Markdown(u), "- runtime version: unread") {
		t.Errorf("an unread runtime reads as %v:\n%s", u.Numbers.Runtime, Markdown(u))
	}
}

// The night's reads say why a line is unread: no Engine wired, a read that
// failed, or a runtime that reported no version; a read that found no size
// is none measured, not unread. The sizes are asked from the day before the
// night's start, so its start has a measure before it.
//
// What it costs when this fails: a report whose Engine is down says its
// databases hold nothing, or one whose runtime is missing names no reason.
func TestTheNightsReadsSayWhyALineIsUnread(t *testing.T) {
	t.Parallel()
	base := Inputs{Project: "acme", Since: since, Now: now}
	var asked time.Time
	read := func(rows []spec.DatabaseSize, err error) SizesRead {
		return func(string) func(context.Context, time.Time) ([]spec.DatabaseSize, error) {
			return func(_ context.Context, from time.Time) ([]spec.DatabaseSize, error) { asked = from; return rows, err }
		}
	}
	version := func(v string, err error) func(context.Context) (string, error) {
		return func(context.Context) (string, error) { return v, err }
	}
	if got := base.WithNight(t.Context(), nil, "/state", nil); got.Sizes != nil || got.SizesErr == "" || got.RuntimeErr == "" {
		t.Errorf("no reads wired: %+v", got)
	}
	if got := base.WithNight(t.Context(), read(nil, errors.New("skein-engine is not up")), "/state", version("", errors.New("claude: not found"))); got.SizesErr != "skein-engine is not up" || got.RuntimeErr != "claude: not found" {
		t.Errorf("failed reads: %+v", got)
	}
	got := base.WithNight(t.Context(), read(nil, nil), "/state", version("  ", nil))
	if got.Sizes == nil || len(got.Sizes) != 0 || got.SizesErr != "" || got.RuntimeErr == "" {
		t.Errorf("an empty read and a blank version: %+v", got)
	}
	if !asked.Equal(since.AddDate(0, 0, -1)) {
		t.Errorf("the sizes were asked from %v, want the day before %v", asked, since)
	}
	if got := base.WithNight(t.Context(), read(nil, nil), "", version("2.1.400\n", nil)); got.SizesErr == "" || got.Runtime != "2.1.400" {
		t.Errorf("no state folder, a version with its newline: %+v", got)
	}
}
