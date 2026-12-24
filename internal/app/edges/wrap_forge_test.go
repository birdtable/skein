package edges

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/tickets"
)

// aForge is a forge adapter's row of the table of edges, made up.
var aForge = Link{Adapter: "forge/acme", Direction: "out, network", Protocol: "HTTPS, read-only", R9: "closed at the gate"}

// fakeForge answers each method with its own value, or err for every one.
type fakeForge struct{ err error }

func (f fakeForge) State(context.Context, string) (string, error) { return "open|v0.2.1", f.err }
func (f fakeForge) DefaultBranch(context.Context, string) (string, error) {
	return "main", f.err
}
func (f fakeForge) Protection(context.Context, string, string) (spec.Protection, error) {
	n := 1
	return spec.Protection{Reviews: &n, Checks: []string{"check"}}, f.err
}
func (f fakeForge) Reviews(context.Context, string) ([]spec.Review, error) {
	return []spec.Review{{Author: "hub", State: "APPROVED"}}, f.err
}
func (f fakeForge) Checks(context.Context, string, string) ([]spec.Check, error) {
	return []spec.Check{{Name: "check", State: "SUCCESS"}}, f.err
}
func (f fakeForge) Runs(context.Context, string, time.Time) ([]spec.CIRun, error) {
	return []spec.CIRun{{ID: "7", Status: "completed"}}, f.err
}
func (f fakeForge) RunList(context.Context, string, time.Time, time.Time) ([]spec.CIRun, error) {
	return []spec.CIRun{{ID: "8", Status: "queued"}}, f.err
}
func (f fakeForge) Run(context.Context, string, string) (spec.CIRun, error) {
	return spec.CIRun{ID: "7", Status: "completed"}, f.err
}
func (f fakeForge) Pulls(context.Context, string) ([]spec.Pull, error) {
	return []spec.Pull{{Repo: "acme/shop", Number: 63, Branch: "skein/builder-2", HeadSHA: "9f3c2a1"}}, f.err
}

// Every outside call is an adapter call and is recorded. The
// wrapped forge returns, for every method, what the forge it wraps
// returns, the very error among it, and appends one skein.edge.forge event
// a call: ok, or failed with the error's reason code. Wrapping it links
// the forge's row, so the forge is listed before it is called.
//
// What it costs when this fails: a bank's operator reads the record of what
// left the machine and misses the forge calls a method made unrecorded, or
// a wrapper that changes an answer moves a gate's verdict.
func TestWrapForge(t *testing.T) {
	freshLinks(t)
	ctx := context.Background()
	for _, c := range []struct {
		name    string
		err     error
		outcome spec.Outcome
		reason  string
	}{
		{"ok", nil, spec.OutcomeOK, ""},
		{"failed", authErr{}, spec.OutcomeFailed, "auth"},
	} {
		inner := fakeForge{err: c.err}
		for _, m := range []struct {
			op   string
			call func(spec.Forge) (any, error)
		}{
			{"state", func(f spec.Forge) (any, error) { return f.State(ctx, "acme/shop#12") }},
			{"default_branch", func(f spec.Forge) (any, error) { return f.DefaultBranch(ctx, "acme/shop") }},
			{"protection", func(f spec.Forge) (any, error) { return f.Protection(ctx, "acme/shop", "main") }},
			{"reviews", func(f spec.Forge) (any, error) { return f.Reviews(ctx, "acme/shop#12") }},
			{"checks", func(f spec.Forge) (any, error) { return f.Checks(ctx, "acme/shop", "3f2a9c1") }},
			{"pulls", func(f spec.Forge) (any, error) { return f.Pulls(ctx, "acme/shop") }},
			{"runs", func(f spec.Forge) (any, error) { return f.Runs(ctx, "acme/shop", time.Time{}) }},
			{"run", func(f spec.Forge) (any, error) { return f.Run(ctx, "acme/shop", "7") }},
			{"run_list", func(f spec.Forge) (any, error) {
				return f.(spec.RunLists).RunList(ctx, "acme/shop", time.Time{}, time.Time{})
			}},
			{"run_log", func(f spec.Forge) (any, error) { return f.RunLog(ctx, "acme/shop", "docs/runs/2026-12-09.md", "") }},
			{"put_run_log", func(f spec.Forge) (any, error) {
				return f.PutRunLog(ctx, spec.RunLogPut{Repo: "acme/shop", Runs: "docs/runs", File: "docs/runs/2026-12-09.md", Text: "x\n", Message: "runs: hub"})
			}},
		} {
			t.Run(c.name+"/"+m.op, func(t *testing.T) {
				var got []event.Event
				rec := &Recorder{Project: "acme", Append: func(e event.Event) error { got = append(got, e); return nil }}
				w, err := WrapForge(inner, rec, aForge)
				if err != nil {
					t.Fatal(err)
				}
				want, wantErr := m.call(inner)
				out, err := m.call(w)
				if !reflect.DeepEqual(out, want) || !errors.Is(err, wantErr) || (wantErr == nil) != (err == nil) {
					t.Errorf("wrapped = %v, %v; the forge's own = %v, %v", out, err, want, wantErr)
				}
				if len(got) != 1 {
					t.Fatalf("%d edge events, want 1", len(got))
				}
				e := edgeOf(t, got[0])
				if got[0].Kind != spec.Kind("forge", m.op) || e.Outcome != c.outcome || e.Reason != c.reason {
					t.Errorf("event %s: %+v, want outcome %s reason %q", got[0].Kind, e, c.outcome, c.reason)
				}
			})
		}
	}
	if l := Linked(); !reflect.DeepEqual(l, []Link{aForge}) {
		t.Errorf("Linked = %v, want the forge alone", l)
	}
}

// A wrapped forge keeps the forge adapter's one optional role, the ticket
// reader (tickets.Tickets, its State): a type assertion on the wrapped value
// still finds it, so a caller that asks for the role is not handed less once
// cmd/skein wraps the forge (hub, 23:33Z).
//
// What it costs when this fails: the held-note words that read a ticket's
// state go unread on every machine once the forge is wrapped.
func TestAWrappedForgeKeepsItsRoles(t *testing.T) {
	freshLinks(t)
	w, err := WrapForge(fakeForge{}, &Recorder{Append: func(event.Event) error { return nil }}, aForge)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := w.(tickets.Tickets); !ok {
		t.Error("the wrapped forge is no tickets.Tickets")
	}
}

func (f fakeForge) RunLog(context.Context, string, string, string) (spec.RunLogFile, error) {
	return spec.RunLogFile{Text: "NOW (hub): x\n", Version: "2a", Commit: "1b"}, f.err
}

func (f fakeForge) PutRunLog(context.Context, spec.RunLogPut) (string, error) { return "3c", f.err }
