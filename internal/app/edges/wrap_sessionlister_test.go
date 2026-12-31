package edges

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// fakeLister is a session lister and a setup env that answers what the
// test set.
type fakeLister struct {
	listing spec.SessionListing
	calls   []string
}

func (f *fakeLister) List(_ context.Context, _ spec.Liveness, homes []spec.Home) spec.SessionListing {
	f.calls = append(f.calls, "list "+homes[0].Label)
	return f.listing
}

func (f *fakeLister) Program() string       { return "cli" }
func (f *fakeLister) EnvSettings() []string { return []string{"CLI_HOME"} }

// A wrapped session lister returns what the one underneath returns, for
// every method; its List appends one skein.edge.runtime.<name>.session_list
// event, failed with the reason unread where a home's own list could not
// be read (B-106), and Program and EnvSettings, which run nothing, append
// none. It is linked once (7.7 rule 10).
//
// What it costs when this fails: the read that holds every start (B-106)
// is in no record, so nothing says why the starts were held, or the
// wrapper changes what a caller gets back.
func TestWrapSessionLister(t *testing.T) {
	freshLinks(t)
	homes := []spec.Home{{Label: "default", Dir: "/box/.cli", Default: true}, {Label: "work", Dir: "/box/.cli-work"}}
	read := spec.SessionListing{Reads: []spec.SessionRead{{Path: "/box/.cli/sessions/1.json", Source: spec.SourceList, Home: "default"}}}
	noList := spec.SessionListing{Reads: read.Reads, Unread: []string{"work: its list: exit 1"}, NoList: []string{"work: its list: exit 1"}}
	for _, listing := range []spec.SessionListing{read, noList} {
		inner, bare := &fakeLister{listing: listing}, &fakeLister{listing: listing}
		var events []event.Event
		r := &Recorder{Now: func() time.Time { return time.Date(2026, 11, 4, 0, 0, 0, 0, time.UTC) },
			Append: func(e event.Event) error { events = append(events, e); return nil }}
		w, err := WrapSessionLister(r, "cli", inner)
		if err != nil {
			t.Fatal(err)
		}
		failed := len(listing.NoList) > 0
		rows := []struct {
			op     string
			events int
			call   func(l interface {
				spec.SessionLister
				spec.SetupEnv
			}) any
		}{
			{"list", 1, func(l interface {
				spec.SessionLister
				spec.SetupEnv
			}) any {
				return l.List(context.Background(), nil, homes)
			}},
			{"program", 0, func(l interface {
				spec.SessionLister
				spec.SetupEnv
			}) any {
				return l.Program()
			}},
			{"env settings", 0, func(l interface {
				spec.SessionLister
				spec.SetupEnv
			}) any {
				return l.EnvSettings()
			}},
		}
		for _, row := range rows {
			before := len(events)
			if got, want := row.call(w), row.call(bare); !reflect.DeepEqual(got, want) {
				t.Errorf("%s (no list %v): the wrapper returned %v, the lister %v", row.op, failed, got, want)
			}
			if n := len(events) - before; n != row.events {
				t.Errorf("%s (no list %v): %d events appended, want %d", row.op, failed, n, row.events)
				continue
			}
			if row.events == 1 {
				checkListEdge(t, events[len(events)-1], failed)
			}
		}
		if !reflect.DeepEqual(inner.calls, bare.calls) || w.Unwrap() != spec.SessionLister(inner) {
			t.Errorf("the lister underneath saw %q, the bare one %q, or Unwrap is not it", inner.calls, bare.calls)
		}
	}
	if got := Linked(); len(got) != 1 || got[0].Adapter != "runtime/cli/sessions" || got[0].Direction != localExecAndFiles {
		t.Errorf("linked: %+v", got)
	}
}

// checkListEdge holds one event to the list it records: its kind, its
// target, and failed with the reason unread where a home's list was not
// read.
func checkListEdge(t *testing.T, ev event.Event, failed bool) {
	t.Helper()
	if ev.Kind != "skein.edge.runtime.cli.session_list" {
		t.Errorf("the event's kind is %s", ev.Kind)
	}
	b, _ := json.Marshal(ev.Data)
	var e spec.Edge
	if err := json.Unmarshal(b, &e); err != nil {
		t.Fatal(err)
	}
	if e.Target != "cli" {
		t.Errorf("the target is %q, want the runtime's name", e.Target)
	}
	switch {
	case !failed && e.Outcome != spec.OutcomeOK:
		t.Errorf("a list that was read is %s, %q", e.Outcome, e.Reason)
	case failed && (e.Outcome != spec.OutcomeFailed || e.Reason != ReasonUnread):
		t.Errorf("a list a home could not read is %s, %q, want failed, unread", e.Outcome, e.Reason)
	}
}

// A list cut off by its limit or by its caller's end is recorded as that, for
// its program may never have run; one a home could not read is unread, also
// where another home's was cut off, and where the lister gave no cause.
//
// What it costs when this fails: an Engine stopped in the middle of a list
// leaves an edge that reads as an answer nobody could read, and the edge test
// counts it as a call its fake never saw.
func TestAListCutOffIsRecordedAsTheCut(t *testing.T) { //nolint:paralleltest // serial: freshLinks swaps the package's links
	canceled, late, exit := fmt.Errorf("default: %w", context.Canceled), fmt.Errorf("work: %w", context.DeadlineExceeded), errors.New("work: exit status 1")
	for _, c := range []struct { //nolint:paralleltest // serial: each WrapSessionLister registers into the package's links
		name string
		errs []error
		want string
	}{
		{"its caller ended", []error{canceled}, ReasonCanceled},
		{"its limit ran out", []error{late}, ReasonTimeout},
		{"both homes were cut off", []error{canceled, late}, ReasonTimeout},
		{"one was cut off and one not read", []error{canceled, exit}, ReasonUnread},
		{"one not read and one was cut off", []error{exit, canceled}, ReasonUnread},
		{"no cause given", nil, ReasonUnread},
	} {
		t.Run(c.name, func(t *testing.T) {
			freshLinks(t)
			var got []spec.Edge
			r := &Recorder{Append: func(e event.Event) error {
				b, err := json.Marshal(e.Data)
				if err != nil {
					return err
				}
				got = append(got, spec.Edge{})
				return json.Unmarshal(b, &got[len(got)-1])
			}}
			w, err := WrapSessionLister(r, "cli", &fakeLister{listing: spec.SessionListing{NoList: []string{"a home: its list"}, NoListErrs: c.errs}})
			if err != nil {
				t.Fatal(err)
			}
			w.List(t.Context(), nil, []spec.Home{{Label: "default"}})
			if len(got) != 1 || got[0].Outcome != spec.OutcomeFailed || got[0].Reason != c.want {
				t.Errorf("recorded %+v, want one failed, %s", got, c.want)
			}
		})
	}
}
