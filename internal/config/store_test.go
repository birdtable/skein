package config

import (
	"errors"
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The hash: the same layers in another key order hash the same, a
// changed instruction file's contents change it, and moving a file without
// changing it does not.
//
// What it costs when this fails: every agent reads as stale after a
// harmless reorder, or a changed card reads as current.
func TestTheHashFollowsTheConfigNotTheText(t *testing.T) {
	a := map[string]string{"skein.toml": roster, "kinds/orchestrator.md": "the hub\n", "kinds/builder.toml": "model = \"sonnet\"\ncontext = 200_000\n", "kinds/builder.md": "card\n"}
	b := map[string]string{"skein.toml": roster, "kinds/orchestrator.md": "the hub\n", "kinds/builder.toml": "# reordered\ncontext = 200_000\n\nmodel   = \"sonnet\"\n", "kinds/builder.md": "card\n"}
	ha, hb := resolve(t, mustTree(t, a), "builder-2").Hash, resolve(t, mustTree(t, b), "builder-2").Hash
	if ha != hb || len(ha) != 12 {
		t.Errorf("reordered: %s and %s", ha, hb)
	}
	a["kinds/builder.md"] = "card, changed\n"
	if hc := resolve(t, mustTree(t, a), "builder-2").Hash; hc == ha {
		t.Error("a changed card left the hash as it was")
	}
	moved := map[string]string{"skein.toml": roster, "kinds/orchestrator.md": "the hub\n", "kinds/builder.toml": b["kinds/builder.toml"], "agents/builder-2.md": "card\n"}
	if hm := resolve(t, mustTree(t, moved), "builder-2").Hash; hm != ha {
		t.Errorf("the same card at the agent's level: %s, want %s", hm, ha)
	}
}

// A start records its config, and diff says what changed since and what
// each change takes. An agent no start recorded is
// unread, never "the same".
//
// What it costs when this fails: a changed roster reads as running, or an
// agent never started reads as current.
func TestDiffComparesWhatTheAgentStartedWith(t *testing.T) {
	d := paths.Dirs{State: isolate.TempDir(t)} // the configs are held in memory by state folder: a folder of this run's own
	files := map[string]string{"skein.toml": roster, "kinds/orchestrator.md": "the hub\n", "kinds/builder.toml": "model = \"sonnet\"\ncontext = 200_000\n", "kinds/builder.md": "card\n"}
	before := resolve(t, mustTree(t, files), "builder-2")
	if _, err := Started(t.Context(), d, "acme", "builder-2"); !errors.Is(err, ErrNotStarted) {
		t.Fatalf("before any start: %v", err)
	}
	if err := Record(t.Context(), d, before); err != nil {
		t.Fatal(err)
	}
	if kept := configs.Of(d.State).Kept(spec.ConfigEffective); len(kept) != 1 || kept[0].Key != before.Hash {
		t.Fatalf("the stored configs: %+v", kept)
	}
	files["kinds/builder.toml"] = "model = \"opus\"\ncontext = 300_000\n"
	files["kinds/builder.md"] = "card, changed\n"
	after := resolve(t, mustTree(t, files), "builder-2")
	started, err := Started(t.Context(), d, "acme", "builder-2")
	if err != nil {
		t.Fatal(err)
	}
	if started.Hash != before.Hash {
		t.Fatalf("started %s, recorded %s", started.Hash, before.Hash)
	}
	got := map[string]Change{}
	for _, c := range Diff(started, after) {
		got[c.Field] = c
	}
	if len(got) != 3 || got["model"].Applies != RestartFresh || got["context"] != (Change{Field: "context", Old: "200,000", New: "300,000", Applies: RestartResume}) ||
		got["instructions"].Applies != NextCompaction {
		t.Errorf("diff: %+v", got)
	}
	if d := Diff(after, after); len(d) != 0 {
		t.Errorf("a config differs from itself: %+v", d)
	}
	if _, err := Stored(t.Context(), d, "acme", "builder-2", "../../x"); err == nil {
		t.Error("a hash that is a path was read")
	}
	if err := Record(t.Context(), d, resolve(t, mustTree(t, files), "builder")); err == nil {
		t.Error("an instance's config was recorded with no name")
	}
}

// A start keeps the hash it started with and the flags the runtime passed,
// names alone: Started reads the config back, and a word that is not a
// flag's name is refused before anything is kept (G-052, R6).
//
// What it costs when this fails: a value, a session id or a path, is kept
// in skein's state beside the config; or an agent started with flags
// reads as never started.
func TestAStartKeepsTheFlagNames(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)} // the configs are held in memory by state folder: a folder of this run's own
	e := resolve(t, mustTree(t, map[string]string{"skein.toml": roster, "kinds/orchestrator.md": "the hub\n", "kinds/builder.toml": "model = \"sonnet\"\n"}), "builder-2")
	for _, bad := range []string{"opus", "--model opus", "--settings=/state/settings.json", "8f14e45f-ceea-467a-9a36-dedd4bea2543", ""} {
		if err := Record(t.Context(), d, e, "--session-id", bad); err == nil {
			t.Errorf("%q was taken as a flag's name", bad)
		}
	}
	if _, err := Started(t.Context(), d, "acme", "builder-2"); !errors.Is(err, ErrNotStarted) {
		t.Fatalf("a refused record kept a start: %v", err)
	}
	if err := Record(t.Context(), d, e, "--session-id", "--model", "--autocompact", "--remote-control"); err != nil {
		t.Fatal(err)
	}
	row, err := configs.Of(d.State).StartedConfig(t.Context(), "acme", "builder-2")
	if want := []string{"--session-id", "--model", "--autocompact", "--remote-control"}; err != nil || row.Key != e.Hash || !slices.Equal(row.Flags, want) {
		t.Errorf("the start kept %s %q %v, want %s %q", row.Key, row.Flags, err, e.Hash, want)
	}
	if got, err := Started(t.Context(), d, "acme", "builder-2"); err != nil || got.Hash != e.Hash {
		t.Errorf("read back: %s %v", got.Hash, err)
	}
	if err := Record(t.Context(), d, e); err != nil {
		t.Fatal(err)
	}
	if row, _ := configs.Of(d.State).StartedConfig(t.Context(), "acme", "builder-2"); row.Flags != nil {
		t.Errorf("no flags: %q", row.Flags)
	}
}

// With the Engine down a start's config is unread, never "not started"
// nor the same as now (R5), and where no Engine ever ran nothing was
// started, so there is nothing to compare.
//
// What it costs when this fails: the plan reads an agent whose config it
// could not read as never started, and shows no drift for a key that
// changed.
func TestAConfigTheEngineCannotAnswerForIsUnread(t *testing.T) {
	t.Parallel()
	down, never := paths.Dirs{State: isolate.TempDir(t)}, paths.Dirs{State: isolate.TempDir(t)} // this run's own, as above
	configs.Of(down.State).Break(spec.ErrEngineDown)
	configs.Of(never.State).Break(spec.ErrEngineNeverRan)
	if _, err := Started(t.Context(), down, "acme", "builder-2"); err == nil || errors.Is(err, ErrNotStarted) {
		t.Errorf("the Engine down: %v, want unread", err)
	}
	if _, err := Started(t.Context(), never, "acme", "builder-2"); !errors.Is(err, ErrNotStarted) {
		t.Errorf("no Engine ever ran: %v, want ErrNotStarted", err)
	}
}
