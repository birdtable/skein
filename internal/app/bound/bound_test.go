package bound_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/step"
	"github.com/birdtable/skein/internal/tooling/isolate"
	"github.com/birdtable/skein/internal/tooling/leftstep"
)

// Every field of the binding comes back through bound as it went in: the
// run, the step and whether a turn is under way, which the hook stamps,
// with the rest. bound is the one way a surface reads the file.
//
// What it costs when this fails: a field the hook writes reads back empty,
// and a stop or the view says the agent has no run, or is idle mid turn.
func TestBoundReadsBackEveryFieldItWrote(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: t.TempDir()}
	pid := 4101
	at := time.Date(2026, 10, 21, 9, 0, 0, 0, time.UTC)
	want := bound.Binding{Schema: bound.Schema, Project: "acme", Agent: "hub", SessionID: "s-1", Transcript: "/w/s-1.jsonl", Cwd: "/w/acme/hub",
		PID: &pid, PIDStart: "Wed Oct 21 09:00:00 2026", Source: "startup", Config: "c0ffee", Home: "work", Account: "work",
		AccountBy: bound.AccountByCommand, RunID: "01JDQ8Z4XKV3MW0000000000AA", At: at}
	full := reflect.ValueOf(&want).Elem()
	for i := range full.NumField() {
		if f := full.Field(i); f.IsZero() {
			switch f.Kind() {
			case reflect.String:
				f.SetString("x-" + full.Type().Field(i).Name)
			case reflect.Bool:
				f.SetBool(true)
			case reflect.Int, reflect.Int64:
				f.SetInt(3)
			default:
				t.Fatalf("give %s a value in the test", full.Type().Field(i).Name)
			}
		}
	}
	if err := bound.Write(t.Context(), d, want); err != nil {
		t.Fatal(err)
	}
	got, err := bound.Read(t.Context(), d, "acme", "hub")
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("bound read back\n%+v, %v\nwant %+v", got, err, want)
	}
	if _, err := bound.Read(t.Context(), d, "acme", "nobody"); err != bound.ErrNone { //nolint:errorlint // the sentinel itself, as callers test it
		t.Errorf("no binding: %v", err)
	}
}

// A binding read where no Engine has ever run is no binding: nothing was
// ever bound there. An Engine that ran and does not answer is unread, never
// none, and so is a program that wired no bindings.
//
// What it costs when this fails: a machine before its first start reads
// every agent as unknown, or a machine whose Engine is down reads a running
// agent as never started.
func TestABindingWhereNoEngineRanIsNone(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: "/state/never-ran"} // the bindings are the test's own, held in memory by state folder
	bindings.Of(d.State).Break(spec.ErrEngineNeverRan)
	if _, err := bound.Read(t.Context(), d, "acme", "hub"); !errors.Is(err, bound.ErrNone) {
		t.Errorf("no Engine ever ran: %v, want ErrNone", err)
	}
	down := paths.Dirs{State: "/state/down"}
	bindings.Of(down.State).Break(spec.ErrEngineDown)
	if _, err := bound.Read(t.Context(), down, "acme", "hub"); err == nil || errors.Is(err, bound.ErrNone) {
		t.Errorf("an Engine that does not answer: %v, want unread", err)
	}
	if _, err := bound.Read(t.Context(), paths.Dirs{}, "acme", "hub"); err == nil || errors.Is(err, bound.ErrNone) {
		t.Errorf("no state folder: %v, want unread", err)
	}
}

// A binding says which home and account its session runs on and
// whether a command chose it, and a completed stop's ClearAccountBy hands
// the choice back to the roster, keeping the rest. An agent with no binding
// is nothing to clear, and a binding the roster chose is left as it is.
//
// What it costs when this fails: a command's --account outlives the stop it
// was meant to end at, or a stop clears the home a session runs on.
func TestABindingSaysWhichAccountItRunsOn(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: "/state/accounts"} // the bindings are the test's own, held in memory by state folder
	want := bound.Binding{Project: "acme", Agent: "hub", SessionID: "s-1", Home: "work", Account: "work", AccountBy: bound.AccountByCommand}
	if err := bound.Write(t.Context(), d, want); err != nil {
		t.Fatal(err)
	}
	got, err := bound.Read(t.Context(), d, "acme", "hub")
	if err != nil || got.Schema != bound.Schema || got.Home != "work" || got.Account != "work" || got.AccountBy != bound.AccountByCommand {
		t.Fatalf("%+v %v", got, err)
	}
	if err := bound.ClearAccountBy(t.Context(), d, "acme", "hub"); err != nil {
		t.Fatal(err)
	}
	if got, _ = bound.Read(t.Context(), d, "acme", "hub"); got.AccountBy != bound.AccountByRoster || got.Home != "work" || got.SessionID != "s-1" {
		t.Errorf("cleared: %+v", got)
	}
	if err := bound.ClearAccountBy(t.Context(), d, "acme", "nobody"); err != nil {
		t.Errorf("no binding: %v", err)
	}
	roster := bound.Binding{Project: "acme", Agent: "lead", SessionID: "s-2", Home: "work", AccountBy: bound.AccountByRoster}
	if err := bound.Write(t.Context(), d, roster); err != nil {
		t.Fatal(err)
	}
	before, _ := bound.Read(t.Context(), d, "acme", "lead")
	if err := bound.ClearAccountBy(t.Context(), d, "acme", "lead"); err != nil {
		t.Fatal(err)
	}
	if after, _ := bound.Read(t.Context(), d, "acme", "lead"); !after.At.Equal(before.At) || after.AccountBy != bound.AccountByRoster {
		t.Errorf("a binding the roster chose was rewritten: %+v, was %+v", after, before)
	}
}

// A command's binding write waits as long as a write through the Engine
// may take, never a read's short wait: the first write to a fleet makes its
// database, which a loaded machine takes seconds over.
//
// What it costs when this fails: adopt on a loaded machine writes
// skein.toml and then says it could not write the binding, so the agent's
// next start is fresh and its conversation is not resumed.
func TestABindingsWriteWaitsAsLongAsAnEngineWriteMay(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	if err := bound.Write(t.Context(), d, bound.Binding{Project: "acme", Agent: "hub", SessionID: "s-1"}); err != nil {
		t.Fatal(err)
	}
	if got, ok := bindings.Of(d.State).Within(); !ok || got < spec.EngineWriteWait-5*time.Second {
		t.Errorf("the write was given %v (a deadline: %v), want about %v", got, ok, spec.EngineWriteWait)
	}
}

// A cache of a fleet's bindings answers each agent from one list: the agent
// with a row is read whole, one with none is ErrNone, and a list the Engine
// could not answer is unread for every agent, never none.
//
// What it costs when this fails: a round reads an agent the Engine could
// not answer for as never started, or asks the Engine once an agent.
func TestACachedFleetReadsEachAgentFromOneList(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: "/state/cached"}
	if err := bindings.Of(d.State).PutBinding(t.Context(), spec.Binding{Project: "acme", Agent: "hub", SessionID: "s-1", At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	c := bound.NewCache(d, "acme")
	if b, err := c.Read(t.Context(), "hub"); err != nil || b.SessionID != "s-1" {
		t.Errorf("hub: %+v, %v, want s-1", b, err)
	}
	if _, err := c.Read(t.Context(), "builder"); !errors.Is(err, bound.ErrNone) {
		t.Errorf("an agent with no row: %v, want ErrNone", err)
	}
	ctx := bound.WithCache(t.Context(), c)
	if b, err := bound.Read(ctx, d, "acme", "hub"); err != nil || b.SessionID != "s-1" {
		t.Errorf("Read with the cache: %+v, %v", b, err)
	}
	down := paths.Dirs{State: "/state/cached-down"}
	bindings.Of(down.State).Break(spec.ErrEngineDown)
	for _, agent := range []string{"hub", "builder"} {
		if _, err := bound.NewCache(down, "acme").Read(t.Context(), agent); err == nil || errors.Is(err, bound.ErrNone) {
			t.Errorf("%s with an Engine that does not answer: %v, want unread", agent, err)
		}
	}
}

// A step that was left binds nothing.
//
// What it costs when this fails: a round its fleet gave up on puts an agent
// back on the session the next round has just replaced.
func TestAStepThatWasLeftBindsNothing(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	b := bound.Binding{Project: "acme", Agent: "hub", SessionID: "s-1"}
	if err := bound.Write(leftstep.Context(t), d, b); !errors.Is(err, step.ErrLeft) {
		t.Errorf("a binding written for a step that was left: %v, want it refused", err)
	}
	if got, err := bound.Read(t.Context(), d, "acme", "hub"); !errors.Is(err, bound.ErrNone) {
		t.Errorf("after it hub is bound to %+v, %v; want no binding", got, err)
	}
}
