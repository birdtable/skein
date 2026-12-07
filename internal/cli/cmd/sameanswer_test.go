package cmd

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	runclaude "github.com/birdtable/skein/internal/adapters/runtime/claude"
	"github.com/birdtable/skein/internal/app/observe"
	api "github.com/birdtable/skein/internal/app/query/shape"
	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/index"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/readtest"
	"github.com/birdtable/skein/internal/view/read"
)

// Status and the view (#250)
// read the same machine through observe and say the same state of every
// agent, from the same source, save where a ticket says they still decide
// apart (observe.Drift). Each of those is pinned here by its ticket, both
// answers as they are, so settling one is one line. The view reads a spool
// through its index and status the Engine's rows of the same events, so an
// agent the hook events decide is decided by them on both sides, and the rest
// by the same list or records.
//
// What it costs when this fails: status says an agent works while the
// page says it stopped, or the two name different readers for one state,
// and neither can be trusted.
func TestStatusAndTheViewSayTheSame(t *testing.T) {
	ctx := context.Background()
	cfg := readtest.Config(t)
	table := readtest.Table()
	swap(t, &liveness, func(pid int, start string) spec.Tri {
		if table.Alive(pid, start) {
			return spec.Yes
		}
		return spec.No
	})
	reads, err := runclaude.Records{Dir: filepath.Join(cfg.ClaudeDir, "sessions")}.Sessions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Dirs.State = filepath.Join(os.Getenv("XDG_STATE_HOME"), "skein")
	hx, rows := sharedHooks(t, cfg.Dirs.State)
	cfg.LastHooks = rowsOf(hx)
	swap(t, &EngineReads, func(string) spec.EngineReads { return engineReads{hooks: rows} })
	type answer struct{ status, view string }
	pinned := map[string]answer{
		// #449: no record and no binding, and transcripts in its folder. The
		// view takes them as a run the ledger does not hold, unknown; status
		// reads no transcript and takes the ledger's word, not started.
		"acme/builder-2": {"not started", "unknown"},
	}
	// the hook events decide these, and nothing else would say them
	hooked := map[string]string{"acme/hub": string(contract.WaitingOnYou), "acme/shop-lead": string(contract.Idle)}
	for _, project := range []string{"acme", "tidy"} {
		f, err := formation.Load(envDirs(t), filepath.Join(readtest.Root(), project, "skein.toml"))
		if err != nil {
			t.Fatal(err)
		}
		view := viewSays(t, cfg, project)
		st := statusRead{dirs: envDirs(t)}.report(f, reads)
		if len(st.Agents) == 0 {
			t.Fatalf("%s: status read no agent", project)
		}
		for _, a := range st.Agents {
			key := project + "/" + a.Name
			v := view[a.Name]
			if want, ok := pinned[key]; ok {
				if got := (answer{a.State, v.state}); got != want {
					t.Errorf("%s: status %q and the view %q, pinned as %q and %q", key, got.status, got.view, want.status, want.view)
				}
				continue
			}
			if a.State != v.state || a.Source != v.source {
				t.Errorf("%s: status says %q from %q (%s), the view %q from %q", key, a.State, a.Source, a.Why, v.state, v.source)
			}
			if want, ok := hooked[key]; ok && (a.State != want || a.Source != state.SourceHook) {
				t.Errorf("%s: %q from %q, want %q from the hook events", key, a.State, a.Source, want)
			}
		}
	}
}

// said is a state and the source that said it.
type said struct{ state, source string }

// viewSays is each agent's state and source in the view's live snapshot of
// project, and acme's names the hook among its sources.
func viewSays(t *testing.T, cfg read.Config, project string) map[string]said {
	t.Helper()
	s, err := read.New(cfg).Snapshot(context.Background(), project, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if project == "acme" && !slices.Contains(s.Sources, api.FromHook) {
		t.Errorf("acme's snapshot names no hook among its sources: %v", s.Sources)
	}
	out := map[string]said{}
	for _, a := range s.Agents {
		src := ""
		if a.StateSource != nil {
			src = string(*a.StateSource)
		}
		out[a.Name] = said{a.State, src}
	}
	return out
}

// sharedHooks is the hook events as each side reads them: the index the view
// reads, fed acme's spool under stateDir to its end, and the Engine's rows of
// the same events, which status reads. hub asked for a permission, and
// shop-lead's turn ended.
func sharedHooks(t *testing.T, stateDir string) (observe.HookIndex, []spec.LastHook) {
	t.Helper()
	ctx := context.Background()
	dir, err := spool.Dir(paths.Dirs{State: stateDir}, "acme")
	if err != nil || dir != filepath.Join(stateDir, "acme", "events") {
		t.Fatalf("status's spool %q and the view's %q are not one folder: %v", dir, filepath.Join(stateDir, "acme", "events"), err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	var lines []byte
	last := map[string]spec.LastHook{}
	for i, e := range []struct{ agent, session, kind, why string }{
		{"hub", "11111111-1111-4111-8111-111111111111", spool.TurnStart, ""},
		{"hub", "11111111-1111-4111-8111-111111111111", spool.Attention, "permission"},
		{"shop-lead", "22222222-2222-4222-8222-222222222222", spool.TurnEnd, ""},
	} {
		ev := spool.Event{V: spool.Version, ID: string(rune('a' + i)), TS: readtest.Now.Add(time.Duration(i-10) * time.Minute), Project: "acme",
			Agent: e.agent, Session: e.session, Kind: e.kind, Src: "hook"}
		if e.why != "" {
			ev.Data = map[string]any{"why": e.why}
		}
		last[e.session] = spec.LastHook{Session: e.session, Agent: e.agent, Kind: e.kind, Why: e.why, At: ev.TS}
		b, err := spool.Encode(ev)
		if err != nil {
			t.Fatal(err)
		}
		lines = append(append(lines, b...), '\n')
	}
	if err := os.WriteFile(spool.Day(dir, readtest.Now), lines, 0o600); err != nil {
		t.Fatal(err)
	}
	x, err := index.Open(ctx, t.TempDir(), index.Options{Now: func() time.Time { return readtest.Now }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(x.Close)
	if err := spool.Feed(ctx, x.Feeder(), dir, readtest.Now.Add(-hookDays)); err != nil {
		t.Fatal(err)
	}
	if _, err := x.Feeder().Flush(ctx, index.Budget{}); err != nil {
		t.Fatal(err)
	}
	return observe.HookIndex{Held: x.Feeder(), Latest: hookLatest(x.Read())}, slices.Collect(maps.Values(last))
}

// rowsOf is hx's events as skein-engine's rows would hold them.
func rowsOf(hx observe.HookIndex) func(string) observe.HookRows {
	return func(string) observe.HookRows {
		return func(ctx context.Context, sessions []string, _, _ time.Time) ([]spec.LastHook, error) {
			held, err := hx.Latest(ctx, sessions, state.HookKinds, state.HookAfter)
			if err != nil {
				return nil, err
			}
			var out []spec.LastHook
			for s, h := range held {
				out = append(out, spec.LastHook{Session: s, Kind: h.Kind, Why: h.Detail, At: h.At, After: h.ToolAfter})
			}
			return out, nil
		}
	}
}

// hookLatest is r's Latest as observe.Hooks reads it: each session's last
// event of the kinds asked, and whether one of after's came later.
func hookLatest(r index.Reader) func(ctx context.Context, sessions, kinds, after []string) (map[string]*state.HookReading, error) {
	return func(ctx context.Context, sessions, kinds, after []string) (map[string]*state.HookReading, error) {
		ls, err := r.Latest(ctx, index.LatestQuery{Sessions: sessions, Kinds: kinds, After: after})
		if err != nil {
			return nil, err
		}
		out := make(map[string]*state.HookReading, len(ls))
		for s, l := range ls {
			out[s] = &state.HookReading{Session: s, Kind: l.Kind, Detail: l.Detail, At: l.At, ToolAfter: l.After}
		}
		return out, nil
	}
}
