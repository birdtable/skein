package config

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/skein/internal/kernel/paths"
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
	d := paths.Dirs{State: t.TempDir()}
	files := map[string]string{"skein.toml": roster, "kinds/orchestrator.md": "the hub\n", "kinds/builder.toml": "model = \"sonnet\"\ncontext = 200_000\n", "kinds/builder.md": "card\n"}
	before := resolve(t, mustTree(t, files), "builder-2")
	if _, err := Started(d, "acme", "builder-2"); !errors.Is(err, ErrNotStarted) {
		t.Fatalf("before any start: %v", err)
	}
	if err := Record(d, before); err != nil {
		t.Fatal(err)
	}
	dir, _ := Dir(d, "acme", "builder-2")
	if st, err := os.Stat(filepath.Join(dir, before.Hash+".json")); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("the stored config: %v %v", st, err)
	}
	files["kinds/builder.toml"] = "model = \"opus\"\ncontext = 300_000\n"
	files["kinds/builder.md"] = "card, changed\n"
	after := resolve(t, mustTree(t, files), "builder-2")
	started, err := Started(d, "acme", "builder-2")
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
	if len(got) != 3 || got["model"].Applies != RestartFresh || got["context"] != (Change{"context", "200,000", "300,000", RestartResume}) ||
		got["instructions"].Applies != NextCompaction {
		t.Errorf("diff: %+v", got)
	}
	if d := Diff(after, after); len(d) != 0 {
		t.Errorf("a config differs from itself: %+v", d)
	}
	if _, err := Stored(d, "acme", "builder-2", "../../x"); err == nil {
		t.Error("a hash that is a path was read")
	}
	if err := Record(d, resolve(t, mustTree(t, files), "builder")); err == nil {
		t.Error("an instance's config was recorded with no name")
	}
}

// The started file names the hash on its first line and the flags the
// runtime passed on a second, names alone: Started reads the config back
// past them, and a word that is not a flag's name is refused before any
// file is written (G-052, R6).
//
// What it costs when this fails: a value, a session id or a path, is kept
// in skein's state beside the config; or an agent started with flags
// reads as never started.
func TestTheStartedFileListsTheFlagNames(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: t.TempDir()}
	e := resolve(t, mustTree(t, map[string]string{"skein.toml": roster, "kinds/orchestrator.md": "the hub\n", "kinds/builder.toml": "model = \"sonnet\"\n"}), "builder-2")
	for _, bad := range []string{"opus", "--model opus", "--settings=/state/settings.json", "8f14e45f-ceea-467a-9a36-dedd4bea2543", ""} {
		if err := Record(d, e, "--session-id", bad); err == nil {
			t.Errorf("%q was taken as a flag's name", bad)
		}
	}
	if _, err := Started(d, "acme", "builder-2"); !errors.Is(err, ErrNotStarted) {
		t.Fatalf("a refused record wrote the started file: %v", err)
	}
	if err := Record(d, e, "--session-id", "--model", "--autocompact", "--remote-control"); err != nil {
		t.Fatal(err)
	}
	dir, _ := Dir(d, "acme", "builder-2")
	b, err := os.ReadFile(filepath.Join(dir, "started"))
	if want := e.Hash + "\nflags --session-id --model --autocompact --remote-control\n"; err != nil || string(b) != want {
		t.Errorf("started file %q %v, want %q", b, err, want)
	}
	if got, err := Started(d, "acme", "builder-2"); err != nil || got.Hash != e.Hash {
		t.Errorf("read back past the flags: %s %v", got.Hash, err)
	}
	if err := Record(d, e); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "started")); string(b) != e.Hash+"\n" {
		t.Errorf("no flags: %q", b)
	}
}
