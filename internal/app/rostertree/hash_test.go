package rostertree

import (
	"testing"

	domainroster "github.com/birdtable/skein/internal/domain/roster"
)

// The hash: the same layers in another key order hash the same, a
// changed instruction file's contents change it, and moving a file without
// changing it does not.
//
// What it costs when this fails: every agent reads as stale after a
// harmless reorder, or a changed card reads as current.
func TestTheHashFollowsTheConfigNotTheText(t *testing.T) {
	t.Parallel()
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

// Diff names each field two resolves of an agent differ in, with what the
// change takes, and nothing between a config and itself.
//
// What it costs when this fails: a changed roster reads as running.
func TestDiffNamesWhatTwoResolvesDifferIn(t *testing.T) {
	t.Parallel()
	files := map[string]string{"skein.toml": roster, "kinds/orchestrator.md": "the hub\n", "kinds/builder.toml": "model = \"sonnet\"\ncontext = 200_000\n", "kinds/builder.md": "card\n"}
	before := resolve(t, mustTree(t, files), "builder-2")
	files["kinds/builder.toml"] = "model = \"opus\"\ncontext = 300_000\n"
	files["kinds/builder.md"] = "card, changed\n"
	after := resolve(t, mustTree(t, files), "builder-2")
	got := map[string]domainroster.Change{}
	for _, c := range domainroster.Diff(before, after) {
		got[c.Field] = c
	}
	if len(got) != 3 || got["model"].Applies != domainroster.RestartFresh || got["context"] != (domainroster.Change{Field: "context", Old: "200,000", New: "300,000", Applies: domainroster.RestartResume}) ||
		got["instructions"].Applies != domainroster.NextCompaction {
		t.Errorf("diff: %+v", got)
	}
	if d := domainroster.Diff(after, after); len(d) != 0 {
		t.Errorf("a config differs from itself: %+v", d)
	}
}
