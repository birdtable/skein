package index

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/fact"
)

// TestForgeSpendersAreTheHoursTopCallers: the forge calls a spool line
// says are each agent's, REST and GraphQL apart, most calls first, and a
// call before the moment asked for is not counted (#3586).
//
// What it costs when this fails: skein status names the wrong agent as the
// one draining the forge's shared quota, or none, and the hub hunts the
// spender by hand again.
func TestForgeSpendersAreTheHoursTopCallers(t *testing.T) {
	t.Parallel()
	x := open(t, t.TempDir())
	call := func(agent, api string, write bool, mins int, off int64) fact.ForgeCall {
		return fact.ForgeCall{Project: "acme", Agent: agent, API: api, Write: write, At: t0.Add(time.Duration(mins) * time.Minute), Offset: off}
	}
	f := fact.Facts{ForgeCalls: []fact.ForgeCall{
		call("hub", "rest", false, -90, 0), // before the hour asked for
		call("builder-2", "rest", false, 1, 10),
		call("builder-2", "rest", false, 2, 20),
		call("builder-2", "graphql", false, 3, 30),
		call("hub", "graphql", true, 4, 40),
	}}
	p := filepath.Join(t.TempDir(), "2026-12-06.jsonl")
	id := file(t, p, []byte("0123456789012345678901234567890123456789012345678901234567890"))
	id.Kind = Spool
	if _, err := x.Round(ctx, Budget{}, func(tx Tx) error { return tx.Advance(id, p, Position{}, id.Size, nil, f) }); err != nil {
		t.Fatal(err)
	}
	got, err := x.Read().ForgeSpenders(ctx, ForgeQuery{Since: t0.Add(-time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if other, err := x.Read().ForgeSpenders(ctx, ForgeQuery{Project: "tidy", Since: t0.Add(-time.Hour)}); err != nil || len(other) != 0 {
		t.Errorf("another project's spenders = %+v, %v, want none", other, err)
	}
	want := []ForgeSpend{{Project: "acme", Agent: "builder-2", REST: 2, GraphQL: 1}, {Project: "acme", Agent: "hub", GraphQL: 1, Write: 1}}
	if len(got) != len(want) {
		t.Fatalf("ForgeSpenders = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("spender %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}
