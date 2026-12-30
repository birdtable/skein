package cmd

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	api "github.com/birdtable/skein/internal/app/query/shape"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/facts/registry"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/tui"
	"github.com/birdtable/skein/internal/watch"
)

// What reaches an agent is told by its state, and where it waits on a person
// by what the runtime says it waits for: at its prompt a note does, in a
// dialog only keys do, and a state nobody read is neither (R5).
//
// What it costs when this fails: the app offers a reply to an agent held at a
// permission prompt, and the answer waits unread behind it.
func TestTheAppTellsADialogFromAPrompt(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		state, note string
		want        tui.Wait
		holds       string
	}{
		{"idle", "", tui.WaitPrompt, ""},
		{"idle", "limited until its account resets", tui.WaitPrompt, ""},
		{"working", "", tui.WaitNone, ""},
		{"starting", "", tui.WaitNone, ""},
		{"standing down", "", tui.WaitNone, ""},
		{"waiting on you", "permission prompt", tui.WaitDialog, "a permission prompt"},
		{"waiting on you", "question", tui.WaitDialog, "a question"},
		{"waiting on you", "elicitation", tui.WaitDialog, "a question"},
		{"waiting on you", "trust this folder: ~/acme", tui.WaitDialog, "a trust or login step"},
		{"waiting on you", "", tui.WaitDialog, "a question"},
		{"unknown", "", tui.WaitUnread, ""},
		{"exited", "", tui.WaitUnread, ""},
	} {
		x := api.Agent{Name: "hub", State: c.state}
		if c.note != "" {
			x.Annotate = []string{c.note}
		}
		if got, holds := waitOf(x); got != c.want || holds != c.holds {
			t.Errorf("%s, %q: %v at %q, want %v at %q", c.state, c.note, got, holds, c.want, c.holds)
		}
	}
}

// An agent's screen says who it leads or reports to, how full its context is
// and what of its has stalled, and leaves out what was not read.
//
// What it costs when this fails: a person reads a full context as an empty
// one, or another agent's stall as this one's.
func TestTheAppReadsAnAgentsStanding(t *testing.T) {
	t.Parallel()
	used, account := 152_000, "work"
	agents := []api.Agent{
		{Name: "hub", Kind: "declared", Role: "orchestrator", ReportsTo: "operator", State: "idle", Account: &account, Context: &api.Context{Used: &used, Limit: 200_000}},
		{Name: "web-lead", Kind: "declared", ReportsTo: "hub", State: "working", Context: &api.Context{Limit: 200_000}},
		{Name: "web-1", Kind: "declared", ReportsTo: "web-lead", State: "working"},
		{Name: "review-7", Kind: "throwaway", ReportsTo: "operator", State: "working"},
	}
	snap := api.Snapshot{Agents: agents, NeedsYou: []api.NeedsYou{
		{Agent: "web-1", Kind: "stalled", Headline: "its check job has stalled", What: "No CPU time for 22m."},
		{Agent: "hub", Kind: "question", Headline: "waits"},
		{Agent: "web-lead", Kind: "guard at its limit", What: "the cap is full"},
	}}
	read := func(i int) tui.AgentRead {
		var out tui.AgentRead
		readOf(&out, agents[i], snap)
		return out
	}
	if hub := read(0); hub.Kind != "orchestrator" || hub.Place != "leads every team" || hub.Context == nil || *hub.Context != 76 || hub.Account != "work" || hub.Stalled != "" || hub.Needs != "" || !hub.Read {
		t.Errorf("hub reads as %+v", hub)
	}
	if lead := read(1); lead.Place != "leads 1 agent" || lead.Context != nil || lead.Account != "" || lead.Needs != "the cap is full" {
		t.Errorf("web-lead reads as %+v", lead)
	}
	if one := read(2); one.Place != "reports to web-lead" || one.Stalled != "its check job has stalled. No CPU time for 22m." {
		t.Errorf("web-1 reads as %+v", one)
	}
	if got := placeOf(api.Agent{Name: "a", ReportsTo: "b"}, []api.Agent{{Name: "a", Kind: "declared", ReportsTo: "b"}, {Name: "b", Kind: "declared", ReportsTo: "a"}, {Name: "c", Kind: "declared", ReportsTo: "operator"}}); got != "leads 1 agent" {
		t.Errorf("one of two that lead each other %q", got)
	}
}

// The question on an agent's screen is the newest of its own that skein kept
// and nobody answered: an answer closes no notice, so the ledger says it. Its
// words are the question alone, however its lead was told of it.
//
// What it costs when this fails: a person answers a question that was
// answered an hour ago, or the answer is kept as another question's.
func TestTheAppShowsTheQuestionNobodyAnswered(t *testing.T) { //nolint:paralleltest // serial: newProject sets the environment
	newProject(t, fmt.Sprintf(twoAgents, 2))
	d := envDirs(t)
	at := time.Date(2026, 12, 23, 1, 0, 0, 0, time.UTC)
	s := &appSource{d: d}
	put := func(agent, text string, at time.Time) string {
		key := watch.Finding{Agent: agent, Kind: watch.Question, Since: at}.Key()
		for _, to := range []string{"hub", "operator"} {
			n := spec.Notice{Project: "acme", Ask: key, Channel: "inbox", To: to, Agent: agent, Kind: "ask", State: spec.NoticeSent, Created: at.Add(time.Minute), Text: text}
			if err := engineNotices(d.State).AddNotice(t.Context(), n); err != nil {
				t.Fatal(err)
			}
		}
		return key
	}
	ask := func() tui.AgentRead {
		out := tui.AgentRead{Fleet: "acme", Name: "builder"}
		s.question(t.Context(), &out)
		return out
	}
	if got := ask(); got.Question != "" || got.QuestionWhy != "" {
		t.Errorf("with none asked it reads %+v", got)
	}
	first := put("builder", "builder asked a person and went on: Cut v0.4 tonight?", at)
	last := put("builder", "builder asked a person and went on: Which port?", at.Add(time.Hour))
	put("hub", "hub asked a person and went on: Merge now?", at.Add(2*time.Hour))
	if got := ask(); got.Question != "Which port?" || got.Ask != last || got.Asked == nil || !got.Asked.Equal(at.Add(time.Hour)) {
		t.Errorf("the newest question reads %+v", got)
	}
	if err := ledger.Append(d, ledger.Line{At: at.Add(3 * time.Hour), Project: "acme", Agent: "builder", Action: spec.LedgerDecision, Reason: spec.DecisionAnswered + " " + last}); err != nil {
		t.Fatal(err)
	}
	if got := ask(); got.Question != "Cut v0.4 tonight?" || got.Ask != first {
		t.Errorf("once that is answered it reads %+v", got)
	}
	swap(t, &EngineNotices, nil)
	if got := ask(); got.QuestionWhy == "" || got.Question != "" {
		t.Errorf("with no notices to read it reads %+v", got)
	}
}

// Before a person goes into a session the app says how they come back, by the
// launcher that holds it, and why it can't take them where that launcher takes
// nobody in or skein doesn't know the fleet.
//
// What it costs when this fails: a person goes into an agent's session and
// can't find the way out, or is offered a way in that isn't there.
func TestTheAppSaysTheWayIntoASessionAndBack(t *testing.T) { //nolint:paralleltest // serial: newProject sets the environment
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	d := envDirs(t)
	if _, err := registry.Register(d, "acme", p.file, time.Now()); err != nil {
		t.Fatal(err)
	}
	s := &appSource{d: d, here: samePath(p.file)}
	held, err := p.fake.Start(t.Context(), "acme", "builder", spec.Command{Argv: []string{"claude"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := s.wayIn(t.Context(), "acme", "builder"); err == nil || !strings.Contains(err.Error(), "only names the command") {
		t.Errorf("a launcher that takes nobody in: %v", err)
	}
	swap(t, &launcherFor, func(string, spec.LauncherOptions) (spec.Launcher, error) {
		return &attaching{Launcher: p.fake, back: "ctrl+b, then d"}, nil
	})
	in, at, _, err := s.wayIn(t.Context(), "acme", "builder")
	if err != nil || at.Key != held.Key || in.Back(t.Context(), at) != "ctrl+b, then d" {
		t.Errorf("the way in is %+v, %v", at, err)
	}
	if _, _, _, err := s.wayIn(t.Context(), "shop", "builder"); err == nil || !strings.Contains(err.Error(), "no fleet called shop") {
		t.Errorf("a fleet nobody registered: %v", err)
	}
}

// Its log is the newest calls, the newest last, each on one line with what
// it was on and how it went.
//
// What it costs when this fails: a person looking at a stuck agent reads what
// it did an hour ago, or a call still out as one that worked.
func TestAnAgentsLogIsItsNewestCalls(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 23, 10, 0, 0, 0, time.Local)
	yes, no, ms := true, false, int64(65_000)
	steps := []api.Step{
		{At: at.Add(3 * time.Minute), Tool: "Bash", Target: "go test\n  ./..."},
		{At: at.Add(2 * time.Minute), Tool: "Edit", Target: "a.go", OK: &no},
		{At: at.Add(time.Minute), Tool: "Bash", Target: "go build", OK: &yes, Millis: &ms},
	}
	for range 30 {
		steps = append(steps, api.Step{At: at, Tool: "Read", OK: &yes})
	}
	got := logOf(steps)
	if want := []string{"10:00  Read", "10:01  Bash  go build  65s", "10:02  Edit  a.go  failed", "10:03  Bash  go test ./...  no result yet"}; len(got) != appLogLines || !slices.Equal(got[appLogLines-4:], want) {
		t.Errorf("%d lines, ending %q", len(got), got[max(len(got)-4, 0):])
	}
	if len(logOf(nil)) != 0 {
		t.Error("a session that did nothing has a line")
	}
}
