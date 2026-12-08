package read_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/observe"
	api "github.com/birdtable/skein/internal/app/query/shape"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
	"github.com/birdtable/skein/internal/tooling/readtest"
	"github.com/birdtable/skein/internal/view/read"
)

// A past snapshot shows each agent's state as at that moment,
// from its last hook event by then, by the live rule, and names the hook
// as its source: hub working, then waiting on a permission; shop-lead's
// session ended, so exited; builder-2, with no event, unknown, saying why.
// A moment before the first the index holds says so, once, and guesses no
// state.
//
// What it costs when this fails: scrolling the page back shows every
// agent unknown, or a state from after the moment asked about.
func TestAPastSnapshotIsEachAgentsHookEventsByThen(t *testing.T) {
	cfg := readtest.Config(t)
	cfg.Dirs.State = t.TempDir()
	cfg.LastHooks = pastRows
	r := read.New(cfg)
	at := func(ago time.Duration) (api.Snapshot, map[string]api.Agent) {
		t.Helper()
		s, err := r.Snapshot(bg, "acme", readtest.Now.Add(-ago))
		if err != nil {
			t.Fatal(err)
		}
		return s, agents(t, s)
	}
	source := func(a api.Agent) string {
		if a.StateSource == nil {
			return ""
		}
		return string(*a.StateSource)
	}
	s, as := at(150 * time.Minute)
	if hub := as["hub"]; s.Live || hub.State != "working" || source(hub) != "hook" || !slices.Contains(s.Sources, api.FromHook) {
		t.Errorf("two and a half hours ago: hub %s from %q, sources %v", hub.State, source(hub), s.Sources)
	}
	_, as = at(time.Hour)
	if hub := as["hub"]; hub.State != "waiting on you" || source(hub) != "hook" || !slices.Contains(hub.Annotate, "permission prompt") {
		t.Errorf("an hour ago, hub: %+v", hub)
	}
	if lead := as["shop-lead"]; lead.State != "exited" || source(lead) != "hook" {
		t.Errorf("an hour ago, shop-lead: %s from %q", lead.State, source(lead))
	}
	if b := as["builder-2"]; b.State != "unknown" || source(b) != "" || !strings.Contains(b.Why, "no hook event of it") {
		t.Errorf("an hour ago, builder-2: %s from %q: %s", b.State, source(b), b.Why)
	}
	s, as = at(8 * 24 * time.Hour)
	if hub := as["hub"]; hub.State != "unknown" || source(hub) != "" || slices.Contains(s.Sources, api.FromHook) {
		t.Errorf("eight days ago: hub %s from %q, sources %v", hub.State, source(hub), s.Sources)
	}
}

// pastRows are acme's rows: hub began a turn three hours before the
// fixtures' moment and asked for a permission two hours before; shop-lead's
// session ended in between.
func pastRows(string) observe.HookRows {
	return func(_ context.Context, _ []string, from, to time.Time) ([]spec.LastHook, error) {
		var out []spec.LastHook
		for _, e := range []struct {
			agent, session, kind, why string
			ago                       time.Duration
		}{
			{"hub", "11111111-1111-4111-8111-111111111111", spool.TurnStart, "", 3 * time.Hour},
			{"shop-lead", "22222222-2222-4222-8222-222222222222", spool.SessionEnd, "", 150 * time.Minute},
			{"hub", "11111111-1111-4111-8111-111111111111", spool.Attention, "permission", 2 * time.Hour},
		} {
			if at := readtest.Now.Add(-e.ago); !at.Before(from) && !at.After(to) {
				out = append(out, spec.LastHook{Agent: e.agent, Session: e.session, Kind: e.kind, Why: e.why, At: at})
			}
		}
		return out, nil
	}
}

// A past state is what the state rules the view is handed say, never a
// table of its own: a fake's word is the agent's state, and a view given no
// rules reads every past agent unknown, saying it was given none.
//
// What it costs when this fails: the view keeps a second copy of the state
// rules, which drifts from status's, or a view wired without them guesses.
func TestAPastStateIsTheHandedRulesWord(t *testing.T) { //nolint:paralleltest // serial: readtest.Config sets XDG_STATE_HOME
	cfg := readtest.Config(t)
	cfg.Dirs.State = isolate.TempDir(t)
	cfg.LastHooks = pastRows
	for name, c := range map[string]struct {
		rules      contract.Rules
		state, why string
	}{
		"a fake":   {contract.FakeRules{Said: contract.Derived{State: contract.Starting, Source: "hook"}, Says: true}, "starting", ""},
		"no rules": {nil, "unknown", "given no state rules"},
	} {
		cfg.States = c.rules
		s, err := read.New(cfg).Snapshot(bg, "acme", readtest.Now.Add(-time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		if hub := agents(t, s)["hub"]; hub.State != c.state || !strings.Contains(hub.Why, c.why) {
			t.Errorf("%s: hub %s: %s", name, hub.State, hub.Why)
		}
	}
}
