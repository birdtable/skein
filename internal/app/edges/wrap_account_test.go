package edges

import (
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// anAccount is an account adapter's row of the table of edges, made up.
var anAccount = Link{Adapter: "account/acme", Direction: "in, local file", Protocol: "file read", R9: "closed for a start when declared and unreadable (R4)"}

// fakeAccounts answers each method with its own value, or err for both reads.
type fakeAccounts struct{ err error }

func (f fakeAccounts) Reading(string) (spec.Quota, error) {
	return spec.Quota{Used: 41, Limit: 100, ResetAt: time.Date(2026, 11, 3, 5, 0, 0, 0, time.UTC), Confidence: "read"}, f.err
}
func (f fakeAccounts) Basis(string) (spec.Basis, error) {
	return spec.Basis{Class: "subscription:work", Units: "messages"}, f.err
}
func (f fakeAccounts) Movable(string) ([]spec.Quota, bool, error) { return nil, true, f.err }
func (fakeAccounts) Classes() []spec.Class {
	return []spec.Class{"subscription:work", "apikey:ACME_KEY"}
}

// Every outside call is an adapter call and is recorded. The
// wrapped account reader returns, for every method, what the reader it wraps
// returns, the very error among it. Each read (Reading, Basis) appends one
// skein.edge.account event: ok, or failed with the error's reason code, an
// unread account's included. Classes reads nothing outside and appends none.
// Wrapping it links the account adapter's row.
//
// What it costs when this fails: an account read that left no record, or a
// wrapper that changes a reading and lets a start past the reserve.
func TestWrapAccount(t *testing.T) {
	freshLinks(t)
	for _, c := range []struct {
		name    string
		err     error
		outcome spec.Outcome
		reason  string
	}{
		{"ok", nil, spec.OutcomeOK, ""},
		{"unread", fmt.Errorf("usage file: %w", spec.ErrUnread), spec.OutcomeFailed, ReasonError},
		{"own reason", authErr{}, spec.OutcomeFailed, "auth"},
	} {
		inner := fakeAccounts{err: c.err}
		for _, m := range []struct {
			op     string
			call   func(spec.Accounts) (any, error)
			events int
		}{
			{"reading", func(a spec.Accounts) (any, error) { return a.Reading("work") }, 1},
			{"basis", func(a spec.Accounts) (any, error) { return a.Basis("8f14e45f") }, 1},
			{"classes", func(a spec.Accounts) (any, error) { return a.Classes(), nil }, 0},
		} {
			t.Run(c.name+"/"+m.op, func(t *testing.T) {
				var got []spool.Event
				rec := &Recorder{Project: "acme", Append: func(e spool.Event) error { got = append(got, e); return nil }}
				w, err := WrapAccount(inner, rec, anAccount)
				if err != nil {
					t.Fatal(err)
				}
				want, wantErr := m.call(inner)
				out, err := m.call(w)
				if !reflect.DeepEqual(out, want) || !errors.Is(err, wantErr) || (wantErr == nil) != (err == nil) {
					t.Errorf("wrapped = %v, %v; the reader's own = %v, %v", out, err, want, wantErr)
				}
				if len(got) != m.events {
					t.Fatalf("%d edge events, want %d", len(got), m.events)
				}
				if m.events == 0 {
					return
				}
				e := edgeOf(t, got[0])
				if got[0].Kind != spec.Kind("account", m.op) || e.Outcome != c.outcome || e.Reason != c.reason {
					t.Errorf("event %s: %+v, want outcome %s reason %q", got[0].Kind, e, c.outcome, c.reason)
				}
			})
		}
	}
	if l := Linked(); !reflect.DeepEqual(l, []Link{anAccount}) {
		t.Errorf("Linked = %v, want the account reader alone", l)
	}
}
