package cmd

import (
	"context"
	"maps"
	"path/filepath"
	"slices"
	"testing"
	"time"

	runclaude "github.com/birdtable/skein/internal/adapters/runtime/claude"
	observed "github.com/birdtable/skein/internal/app/observe/contract"
	api "github.com/birdtable/skein/internal/app/query/shape"
	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/readtest"
	"github.com/birdtable/skein/internal/view/read"
)

// Status and the view (#250)
// read the same machine through observe and say the same state of every
// agent, from the same source, save where a ticket says they still decide
// apart (observed.Drift). Each of those is pinned here by its ticket, both
// answers as they are, so settling one is one line. Both read skein-engine's
// rows of the same events, so an agent the hook events decide is decided by
// them on both sides, and the rest by the same list or records.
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
	cfg.Dirs.State = filepath.Join(envDirs(t).State)
	rows := sharedHooks(t, cfg.Dirs.State)
	cfg.LastHooks = rowsOf(rows)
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
		f, err := rostertree.LoadRoster(envDirs(t), filepath.Join(readtest.Root(), project, "skein.toml"))
		if err != nil {
			t.Fatal(err)
		}
		if project == "acme" {
			f.Home = readtest.Home() // absolute on this system, as the view's roster and the records have it
		}
		view := viewSays(t, cfg, project)
		st := statusRead{dirs: envDirs(t)}.report(t.Context(), f, reads)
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
			if want, ok := hooked[key]; ok && (a.State != want || a.Source != contract.SourceHook) {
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

// sharedHooks is the hook events both sides read: acme's events kept under
// stateDir, which status reads as the build's event source, and the
// Engine's rows of the same events. hub asked for a permission, and
// shop-lead's turn ended.
func sharedHooks(t *testing.T, stateDir string) []spec.LastHook {
	t.Helper()
	last := map[string]spec.LastHook{}
	for i, e := range []struct{ agent, session, kind, why string }{
		{"hub", "11111111-1111-4111-8111-111111111111", event.TurnStart, ""},
		{"hub", "11111111-1111-4111-8111-111111111111", event.Attention, "permission"},
		{"shop-lead", "22222222-2222-4222-8222-222222222222", event.TurnEnd, ""},
	} {
		ev := event.Event{V: event.Version, ID: string(rune('a' + i)), TS: readtest.Now.Add(time.Duration(i-10) * time.Minute), Project: "acme",
			Agent: e.agent, Session: e.session, Kind: e.kind, Src: "hook"}
		if e.why != "" {
			ev.Data = map[string]any{"why": e.why}
		}
		last[e.session] = spec.LastHook{Session: e.session, Agent: e.agent, Kind: e.kind, Why: e.why, At: ev.TS}
		if err := book.Append(paths.Dirs{State: stateDir}, ev); err != nil {
			t.Fatal(err)
		}
	}
	return slices.Collect(maps.Values(last))
}

// rowsOf is the events as skein-engine's rows hold them: each of the
// sessions asked's last one, every session's where none are asked.
func rowsOf(last []spec.LastHook) func(string) observed.HookRows {
	return func(string) observed.HookRows {
		return func(_ context.Context, sessions []string, _, _ time.Time) ([]spec.LastHook, error) {
			var out []spec.LastHook
			for _, h := range last {
				if len(sessions) == 0 || slices.Contains(sessions, h.Session) {
					out = append(out, h)
				}
			}
			return out, nil
		}
	}
}
