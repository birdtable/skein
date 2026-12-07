package contract

// The GivenCopies slot's suite: what a Host was last given, kept by fleet,
// each kind replaced whole.

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// GivenCopies checks spec.GivenCopies: a put reads back with its times, a
// second put replaces the kinds it holds and no others, one fleet's put
// leaves another's alone, and a put that is not whole, or names no machine,
// writes nothing.
func GivenCopies(t *testing.T, factory func(*testing.T) spec.GivenCopies) {
	t.Helper()
	hold(t, factory, []promise[spec.GivenCopies]{
		{"a put reads back, each row with when it was given", func(t *testing.T, c spec.GivenCopies) {
			t.Helper()
			put(t, c, everyKind())
			reads(t, c, fleet, everyKind())
		}},
		{"a kind put again is replaced, and a nil kind is left", func(t *testing.T, c spec.GivenCopies) {
			t.Helper()
			put(t, c, everyKind())
			later := givenAt.Add(time.Hour)
			put(t, c, spec.Given{
				Limits:    []spec.GivenLimit{{Name: agentsLimit, Amount: 3, At: later}},
				Approvals: []spec.GivenApproval{},
			})
			want := everyKind()
			want.Limits = []spec.GivenLimit{{Name: agentsLimit, Amount: 3, At: later}}
			want.Approvals = nil
			reads(t, c, fleet, want)
		}},
		{"one fleet's copies are not another's", func(t *testing.T, c spec.GivenCopies) {
			t.Helper()
			put(t, c, everyKind())
			reads(t, c, "tidy", spec.Given{})
		}},
		{"a put that is not whole, or names no machine, writes nothing", func(t *testing.T, c spec.GivenCopies) {
			t.Helper()
			g := everyKind()
			g.Scopes[0].At = time.Time{}
			if err := c.PutGiven(t.Context(), fleet, givenOn, g); err == nil {
				t.Error("a scope with no time was taken")
			}
			if err := c.PutGiven(t.Context(), fleet, "", everyKind()); err == nil {
				t.Error("a put that names no machine was taken")
			}
			reads(t, c, fleet, spec.Given{})
		}},
	})
}

// The suite's made-up names: a fleet, the machine its Host runs on, one of
// its limits and a folder.
const (
	fleet       = "acme"
	givenOn     = "box"
	agentsLimit = "agents"
	folder      = "docs"
	builder     = "builder-2"
)

//nolint:gochecknoglobals // the suite's data, read only
var givenAt = time.Date(2026, 12, 7, 5, 0, 0, 0, time.UTC)

// everyKind is a put holding every kind, each in the order of its key.
func everyKind() spec.Given {
	return spec.Given{
		Config: []spec.GivenConfig{{Agent: "hub", Version: "v1", Effective: json.RawMessage(`{"model":"m"}`), At: givenAt}},
		Leases: []spec.GivenLease{{ScopeKind: "path", Scope: folder, Agent: builder, At: givenAt}},
		Limits: []spec.GivenLimit{{Name: agentsLimit, Amount: 5, At: givenAt}, {Name: "tokens", Amount: 0, At: givenAt}},
		Approvals: []spec.GivenApproval{
			{Decision: "d1", Outcome: "approved", BoundTo: "sha256:ab", At: givenAt},
			{Decision: "d2", Outcome: "approved", At: givenAt},
		},
		Scopes: []spec.GivenScope{{Pattern: "ticket", ExternalID: "7", Scope: json.RawMessage(`["` + folder + `"]`), At: givenAt}},
	}
}

func put(t *testing.T, c spec.GivenCopies, g spec.Given) {
	t.Helper()
	if err := c.PutGiven(t.Context(), fleet, givenOn, g); err != nil {
		t.Fatal(err)
	}
}

// reads fails unless project holds want. The two are compared as JSON,
// their times in UTC.
func reads(t *testing.T, c spec.GivenCopies, project string, want spec.Given) {
	t.Helper()
	got, err := c.LastGiven(t.Context(), project)
	if err != nil {
		t.Fatal(err)
	}
	g, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	w, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	if string(g) != string(w) {
		t.Errorf("%s holds\n%s\nwant\n%s", project, g, w)
	}
}
