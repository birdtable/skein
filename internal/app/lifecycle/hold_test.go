package lifecycle

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/phase"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// holdRoster is acme with a phase file in acme/hq and one state.
func holdRoster(t *testing.T) *formation.Formation {
	t.Helper()
	f, err := formation.Parse("skein.toml", []byte("project = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 2\n"+
		"[phase]\nrepo = \"acme/hq\"\nfile = \"phase.json\"\n[states.building]\nroles = [\"*\"]\nrepos = [\"*\"]\n"+
		"\n[agents]\nhub = { kind = \"lead\", repo = \"acme/hq\" }\n"))
	if err != nil {
		t.Fatal(err)
	}
	return f
}

const heldFile = `{"phase":"building","decision":"AC-11","holds":[{"id":"h1a2b3c","scope":"acme/shop","owner":"hub","until":"v0.5.0 ships","reason":"the push hook changes"}]}`

// A new hold takes the project or a repo as its scope, starts at the
// minute, and its id is the same for the same hold at the same minute;
// one short of its owner, condition or reason, or with a scope that is
// neither, is refused, so no entry a parse would refuse is printed.
//
// What it costs when this fails: skein hold prints an entry that makes the
// phase file unread, which holds every push of the fleet.
func TestANewHoldIsAnEntryThePhaseFileReads(t *testing.T) {
	t.Parallel()
	f := holdRoster(t)
	at := time.Date(2026, 12, 12, 19, 40, 31, 0, time.UTC)
	h, err := NewHold(f, HoldAsk{Scope: "acme/shop", Branch: "release/*", Owner: "hub", Until: "v0.5.0 ships", Reason: "the push hook changes"}, at)
	if err != nil || !strings.HasPrefix(h.ID, "h") || len(h.ID) != 7 || h.Since != "2026-12-12T19:40Z" {
		t.Fatalf("%+v %v", h, err)
	}
	if again, _ := NewHold(f, HoldAsk{Scope: "acme/shop", Branch: "release/*", Owner: "hub", Until: "v0.5.0 ships", Reason: "other words"}, at.Add(20*time.Second)); again.ID != h.ID {
		t.Errorf("the same hold at the same minute: %s and %s", h.ID, again.ID)
	}
	if p, err := phase.Parse([]byte(`{"phase":"building","decision":"AC-11","holds":[` + h.Entry() + `]}`)); err != nil || p.Holds[0] != h {
		t.Errorf("the entry does not read: %+v %v", p, err)
	}
	if h, err := NewHold(f, HoldAsk{Scope: "acme", Branch: "", Owner: "hub", Until: "noon", Reason: "r"}, at); err != nil || h.Scope != "acme" {
		t.Errorf("the project: %+v %v", h, err)
	}
	for name, c := range map[string]struct{ scope, branch, owner, until, reason, says string }{
		"no reason":        {"acme/shop", "", "hub", "noon", " ", "has no reason"},
		"another project":  {"tidy", "", "hub", "noon", "r", "give the project, acme, or a repo"},
		"a path":           {"acme/shop/x", "", "hub", "noon", "r", "is no scope"},
		"a broken pattern": {"acme/shop", "release/[", "hub", "noon", "r", "no pattern"},
	} {
		if _, err := NewHold(f, HoldAsk{Scope: c.scope, Branch: c.branch, Owner: c.owner, Until: c.until, Reason: c.reason}, at); err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v, want %q", name, err, c.says)
		}
	}
}

// The holds now are read past the cache, and a watch round takes the ids
// in force only from a read it trusts: an unread phase is no lift.
//
// What it costs when this fails: a fetch that failed reads as every hold
// lifted, and the Engine's worker wakes every refused agent into another refusal.
func TestTheHoldsAreReadAndAnUnreadPhaseLiftsNone(t *testing.T) {
	t.Parallel()
	f := holdRoster(t)
	now := time.Date(2026, 12, 12, 19, 40, 0, 0, time.UTC)
	dirs := paths.Dirs{State: isolate.TempDir(t), Data: isolate.TempDir(t)}
	src := &phase.Fake{Body: []byte(heldFile)}
	source := func(paths.Dirs, *formation.Formation) (phase.Source, error) { return src, nil }
	holds, _, err := HoldsNow(t.Context(), f, dirs, now, source)
	if err != nil || len(holds) != 1 || holds[0].Owner != "hub" {
		t.Fatalf("%+v %v", holds, err)
	}
	if h, ok := HoldByID(holds, "h1a2b3c"); !ok || h.Scope != "acme/shop" {
		t.Errorf("by id: %+v", h)
	}
	if ids, ok := LiveHolds(f, dirs, now, source)(t.Context()); !ok || !slices.Equal(ids, []string{"h1a2b3c"}) {
		t.Errorf("live: %v %v", ids, ok)
	}
	failing := func(paths.Dirs, *formation.Formation) (phase.Source, error) {
		return &phase.Fake{Err: errors.New("no origin")}, nil
	}
	cold := paths.Dirs{State: isolate.TempDir(t), Data: isolate.TempDir(t)}
	if ids, ok := LiveHolds(f, cold, now, failing)(t.Context()); ok || ids != nil {
		t.Errorf("an unread phase: %v %v", ids, ok)
	}
	if _, _, err := HoldsNow(t.Context(), f, cold, now, failing); err == nil {
		t.Error("an unread phase listed holds")
	}
	if _, _, err := HoldsNow(t.Context(), &formation.Formation{Project: "acme"}, dirs, now, source); !errors.Is(err, ErrNoPhase) {
		t.Errorf("no [phase]: %v", err)
	}
	if ids, ok := LiveHolds(&formation.Formation{Project: "acme"}, dirs, now, source)(t.Context()); !ok || len(ids) != 0 {
		t.Errorf("no [phase] holds nothing: %v %v", ids, ok)
	}
}
