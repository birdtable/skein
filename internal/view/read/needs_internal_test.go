package read

import (
	"context"
	"testing"

	api "github.com/birdtable/skein/internal/app/query/shape"
	"github.com/birdtable/skein/internal/domain/guard"
	guardcontract "github.com/birdtable/skein/internal/domain/guard/contract"
	"github.com/birdtable/skein/internal/domain/state/contract"
)

// A hold's reason in the ledger names the guard that holds the start, read
// from the words the guard itself wrote, so Needs you counts a start only a
// person lifts and leaves one behind its lead.
//
// What it costs when this fails: a fleet full at its cap reads as nothing
// to do, or every start queued behind its lead reads as needing a person.
func TestAHoldNamesItsGuard(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	fleet := &guardcontract.Fleet{Running: 4, ByTeam: map[string]int{"core": 2}, ByKind: map[string]int{"builder": 3}}
	start := guardcontract.Start{Team: "core", Kind: "builder", KindMax: 3, Fleet: fleet}
	for _, c := range []struct {
		reason, want string
	}{
		{guard.Cap{Max: 4}.Check(ctx, start).Reason, "cap"},
		{guard.Share{Cap: 4, Shares: map[string]float64{"core": 0.5}}.Check(ctx, start).Reason, "share"},
		{guard.KindMax{}.Check(ctx, start).Reason, "kind"},
		{"machine cap 24 reached (acme 24)", "machine"},
		{"memory: pressure is critical, and machine.toml refuses at warn", "memory"},
		{"disk below floor: 1G free on /, under the floor of 20G", "disk"},
		{"setup failed: make deps", "setup"},
		{"phase paused allows no builder", "phase"},
		{guardcontract.LimitMark + "14:40 today (5-hour window resets): account-1 is at 100%", "account"},
		{"behind builder-2, which does not fit yet (no backfill)", "queue"},
		{"waits for its parent hub to be at its prompt", "queue"},
		{"", ""},
	} {
		if got := guardcontract.HoldGuard(c.reason); got != c.want {
			t.Errorf("%q names %q, want %q", c.reason, got, c.want)
		}
	}
}

// The view's Needs you is contract.NeedFor's, agent by agent: the one
// function every surface reads.
func TestTheViewsNeedsAreNeedFors(t *testing.T) {
	t.Parallel()
	agents := []api.Agent{
		{Name: "hub", State: string(contract.WaitingOnYou), Annotate: []string{"permission prompt"}},
		{Name: "builder-1", State: string(contract.Queued), Why: "queued: disk below floor: 1G free"},
		{Name: "builder-4", State: string(contract.Queued), Why: "queued: cap 4 reached (4 running)"},
		{Name: "builder-2", State: string(contract.Queued), Why: "queued: behind builder-1"},
		{Name: "builder-3", State: string(contract.Held)},
		{Name: "e2e", State: string(contract.Working)},
	}
	held := map[string]string{"builder-1": "disk", "builder-2": "queue", "builder-4": "cap"}
	got := needsYou("acme", agents, func(n string) string { return held[n] })
	kinds := map[string]string{}
	for _, n := range got {
		kinds[n.Agent] = n.Kind
	}
	for _, a := range agents {
		need, ok := contract.NeedFor(contract.Seen{State: contract.State(a.State), WaitingFor: firstNote(a.Annotate), HeldBy: held[a.Name]})
		if k, listed := kinds[a.Name]; listed != ok || k != string(need) {
			t.Errorf("%s: the view lists %q (%v), NeedFor says %q (%v)", a.Name, k, listed, need, ok)
		}
	}
	if len(got) != 2 {
		t.Errorf("%d needs, want the prompt and the disk: %+v", len(got), got)
	}
}

func firstNote(s []string) string {
	if len(s) == 0 {
		return ""
	}
	return s[0]
}
