package transcript

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/fact"
)

// folded is facts as the index holds them once written: each keyed as its
// table keys it, a later fact of the same key folded in as its statement
// folds it (internal/index/sql.go).
type folded struct {
	Sessions map[string]fact.Session
	Calls    map[string]fact.Call
	Actions  map[string]fact.Action
	Prompts  map[string]fact.Prompt
	Messages map[string]fact.Message
	Totals   map[string]fact.Total
	Lines    map[int64][]any // compactions, failures, prs and work, by their line
	Received map[string]fact.Received
	Bgs      map[string]fact.Background
	Starts   map[int64]fact.Start
}

func fold(fs ...fact.Facts) folded {
	o := folded{map[string]fact.Session{}, map[string]fact.Call{}, map[string]fact.Action{}, map[string]fact.Prompt{},
		map[string]fact.Message{}, map[string]fact.Total{}, map[int64][]any{}, map[string]fact.Received{},
		map[string]fact.Background{}, map[int64]fact.Start{}}
	for _, f := range fs {
		for _, s := range f.Sessions {
			if was, ok := o.Sessions[s.ID]; ok && was.StartedAt.Before(s.StartedAt) {
				s.StartedAt = was.StartedAt
			}
			o.Sessions[s.ID] = s
		}
		for _, c := range f.Calls {
			if was, ok := o.Calls[c.ID]; ok {
				raise(&was, c)
				c = was
			}
			o.Calls[c.ID] = c
		}
		for _, a := range f.Actions {
			o.Actions[a.ID] = ended(o.Actions, a)
		}
		for _, p := range f.Prompts {
			if _, ok := o.Prompts[p.ID]; !ok {
				o.Prompts[p.ID] = p
			}
		}
		for _, m := range f.Messages {
			o.Messages[m.Action] = sent(o.Messages, m)
		}
		o.twoOne(f)
		for _, t := range f.Totals {
			k := t.Session + " " + t.Model
			if was, ok := o.Totals[k]; !ok || !t.At.Before(was.At) {
				o.Totals[k] = t
			}
		}
		o.lines(f)
	}
	return o
}

// raise is k as the index holds it after c, a later fact of its call.
func raise(k *fact.Call, c fact.Call) {
	k.Out, k.Thinking, k.WebSearches = max(k.Out, c.Out), max(k.Thinking, c.Thinking), max(k.WebSearches, c.WebSearches)
	k.StopReason = first(c.StopReason, k.StopReason)
}

// ended is a as the index holds it after its row in m: the first write's,
// with what a later one says of its end.
func ended(m map[string]fact.Action, a fact.Action) fact.Action {
	was, ok := m[a.ID]
	if !ok {
		return a
	}
	if a.OK != nil {
		was.OK = a.OK
	}
	if !a.EndedAt.IsZero() {
		was.EndedAt = a.EndedAt
	}
	if a.ResultOffset != nil {
		was.ResultOffset, was.ResultBytes = a.ResultOffset, a.ResultBytes
	}
	was.Spawned = first(a.Spawned, was.Spawned)
	return was
}

// twoOne folds 2.1's facts: a received message and a start once, a
// background's launch with its newest state.
func (o folded) twoOne(f fact.Facts) {
	for _, r := range f.Received {
		k := fmt.Sprint(r.Offset, "/", r.Seq)
		if _, ok := o.Received[k]; !ok {
			o.Received[k] = r
		}
	}
	for _, b := range f.Backgrounds {
		if was, ok := o.Bgs[b.Action]; ok {
			was.EndedAt, was.Status, was.Tokens, was.Async, was.Task = b.EndedAt, b.Status, b.Tokens, b.Async, b.Task
			b = was
		}
		o.Bgs[b.Action] = b
	}
	for _, x := range f.Starts {
		o.Starts[x.Offset] = x
	}
}

// sent is m as the index holds it after its row in ms: each column the
// newest fact that gave one, as stMessage's coalesce keeps it.
func sent(ms map[string]fact.Message, m fact.Message) fact.Message {
	was, ok := ms[m.Action]
	if !ok {
		return m
	}
	was.ToName, was.Summary, was.TextSum, was.MsgID = first(m.ToName, was.ToName), first(m.Summary, was.Summary), first(m.TextSum, was.TextSum), first(m.MsgID, was.MsgID)
	if m.OK != nil {
		was.OK = m.OK
	}
	if m.LineBytes > 0 {
		was.LineBytes = m.LineBytes
	}
	return was
}

// lines folds the facts keyed by their line.
func (o folded) lines(f fact.Facts) {
	for _, c := range f.Compactions {
		o.Lines[c.Offset] = []any{c}
	}
	for _, x := range f.Failures {
		o.Lines[x.Offset] = []any{x}
	}
	for _, p := range f.PRs {
		o.Lines[p.Offset] = append(o.Lines[p.Offset][:0:0], p)
	}
	for _, w := range f.Work {
		o.Lines[w.Offset] = append(o.Lines[w.Offset], w)
	}
}

// emitted is b's facts, read by one parser to the end.
func emitted(b []byte) fact.Facts {
	p := NewParser("x")
	p.Emit()
	_ = p.Feed(bytes.NewReader(b)) //nolint:errcheck // a bytes.Reader does not fail
	return p.Facts()
}

// split is b's facts read to n by one parser, and the rest by a parser
// resumed from its checkpoint.
func split(t testing.TB, b []byte, n int) (fact.Facts, fact.Facts) {
	p := NewParser("x")
	p.Emit()
	_ = p.Feed(bytes.NewReader(b[:n])) //nolint:errcheck // a bytes.Reader does not fail
	head := p.Facts()
	state, at, err := p.Checkpoint()
	if err != nil {
		t.Fatal(err)
	}
	q, err := Resume(bytes.NewReader(b), "x", state, at, fact.Fold(head, MaxSteps, MaxMessages))
	if err != nil {
		t.Fatal(err)
	}
	if !q.Emitting() {
		t.Fatal("a parser resumed from an emitting one emits nothing")
	}
	_ = q.Feed(bytes.NewReader(b[at:])) //nolint:errcheck // a bytes.Reader does not fail
	return head, q.Facts()
}

// A parser resumed from its checkpoint emits what
// one parser reading the whole file emits, wherever the first stopped, once
// the index has folded each fact into its row. A call cut by the stop is
// written twice, and its second write raises its output.
//
// What it costs when this fails: the index holds other counts after a
// restart than a rebuild gives, from the same files.
//
// Under the race detector it stops at 20 points a fixture, as the resume
// test does.
func TestFactsResumedAreTheFactsOfOneParse(t *testing.T) {
	cuts := 400
	if raceOn {
		cuts = 20
	}
	for k, b := range fixtures(t) {
		want := fold(emitted(b))
		for n := 0; n <= len(b); n += max(1, len(b)/cuts) {
			head, tail := split(t, b, n)
			if got := fold(head, tail); !reflect.DeepEqual(got, want) {
				t.Fatalf("fixture %d resumed at %d of %d:\n got %+v\nwant %+v", k, n, len(b), got, want)
			}
		}
	}
}

// The facts the parser emits over the fixtures, one line each, are a
// golden file a person reads in review. SKEIN_GOLDEN=write (make goldens)
// writes it.
//
// What it costs when this fails: a column the investigation queries read
// changes meaning with a parser change nobody saw.
func TestTheFactsOverTheFixturesAreGolden(t *testing.T) {
	var b strings.Builder
	for _, name := range []string{"testdata/hub.jsonl", "testdata/facts.jsonl", "testdata/facts/subagents/agent-a1.jsonl"} {
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		f := emitted(src)
		fmt.Fprintf(&b, "# %s\n", name)
		for _, part := range []any{f.Sessions, f.Prompts, f.Calls, f.Actions, f.Messages, f.Compactions, f.Failures, f.Totals, f.PRs, f.Work,
			f.Received, f.Backgrounds, f.Starts, f.Steps, f.Artifacts, f.Proofs, f.Decisions, f.Links, f.CostLines} {
			v := reflect.ValueOf(part)
			for i := range v.Len() {
				line, err := json.Marshal(v.Index(i).Interface())
				if err != nil {
					t.Fatal(err)
				}
				fmt.Fprintf(&b, "%s %s\n", v.Index(i).Type().Name(), line)
			}
		}
	}
	got, path := b.String(), "testdata/facts.golden"
	if os.Getenv("SKEIN_GOLDEN") == "write" {
		if err := os.WriteFile(path, []byte(got), 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (SKEIN_GOLDEN=write go test writes it)", err)
	}
	if got != string(want) {
		t.Errorf("%s differs from what the parser emits; SKEIN_GOLDEN=write go test writes it again. Got:\n%s", path, got)
	}
}

// Over the fixture: one call per message, however many lines it spans,
// with its last line's output; an API error is a failure and no call; a
// subagent's lines are its own session under its parent.
func TestFactsCountEachCallOnceAndAnErrorAsNoCall(t *testing.T) {
	main, err := os.ReadFile("testdata/facts.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	f := fold(emitted(main))
	if c := f.Calls["msg_1"]; len(f.Calls) != 5 || c.Out != 40 || c.Thinking != 3 || c.Cache5m != 200 || c.StopReason != "tool_use" || c.Prompt != "p1" {
		t.Errorf("%d calls; msg_1 %+v", len(f.Calls), c)
	}
	if a := f.Actions["toolu_2"]; a.OK == nil || *a.OK || a.ResultOffset == nil || a.EndedAt.Sub(a.At) != 30*time.Second {
		t.Errorf("the failed Bash: %+v", a)
	}
	if a := f.Actions["toolu_3"]; a.Spawned != "a1" {
		t.Errorf("the Agent call spawned %q", a.Spawned)
	}
	if p := f.Prompts["p2"]; p.Origin != "peer" || len(f.Prompts) != 2 {
		t.Errorf("%d prompts; the peer's %+v", len(f.Prompts), p)
	}
	sub, err := os.ReadFile("testdata/facts/subagents/agent-a1.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	s := fold(emitted(sub))
	if x := s.Sessions["a1"]; x.Kind != fact.Subagent || x.Parent != "7c1d2e3f-4a5b-4c6d-8e9f-0a1b2c3d4e5f" || len(s.Calls) != 2 {
		t.Errorf("the subagent: %+v, %d calls", x, len(s.Calls))
	}
}
