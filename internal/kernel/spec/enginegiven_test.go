package spec

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

// What a Host was given crosses the socket as it was: every row of every
// kind, a nil kind null, left as it is in a put, and an empty one empty,
// which clears it; read back, a kind with no rows is nil, unread.
//
// What it costs when this fails: a put meant to leave a kind clears it,
// one meant to clear it leaves it, or a read says a kind was given none
// when nothing says it was given at all.
func TestTheGivenCopiesCrossTheSocketAsTheyWere(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	g := Given{
		Config:    []GivenConfig{{Agent: "builder-2", Version: "v3", Effective: json.RawMessage(`{"cap":2}`), At: at}},
		Leases:    []GivenLease{{ScopeKind: "ticket", Scope: "acme#7", Agent: "builder-2", At: at}},
		Limits:    []GivenLimit{},
		Approvals: []GivenApproval{{Decision: "d-1", Outcome: "approved", BoundTo: "tree:1a2b", At: at}},
	}
	b, err := json.Marshal(EngineGivenOf("acme", g))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"limits":[]`, `"scopes":null`, `"scope_kind":"ticket"`, `"bound_to":"tree:1a2b"`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("the put %s holds no %s", b, want)
		}
	}
	var m EngineGiven
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if got := m.Given(); !reflect.DeepEqual(got, g) || m.Project != "acme" || m.Contract != ContractVersion {
		t.Errorf("the put reads back as %+v for %q (contract %d), want %+v for acme", got, m.Project, m.Contract, g)
	}
	if u := g.Unread(); u.Limits != nil || u.Scopes != nil || len(u.Config) != 1 || len(u.Leases) != 1 || len(u.Approvals) != 1 {
		t.Errorf("unread is %+v, want limits and scopes nil, every row kept", u)
	}
}
