package rostertree

import (
	"os"
	"path/filepath"
	"testing"

	domainroster "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// acme's kinds and its agents' settings live in kinds/ and agents/ beside
// its roster, as v0.4.0 has them: the roster read holds them as it held
// the blocks.
//
// What it costs when this fails: every reader of the roster sees no kind
// and no agent's model, effort or context, and a kind's max holds nothing.
func TestTheRosterHoldsItsKindsAndAgentsFiles(t *testing.T) {
	t.Parallel()
	f, err := LoadRoster(paths.Dirs{}, "testdata/acme.toml")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]domainroster.Kind{}
	for _, k := range f.Kinds {
		got[k.Name] = k
	}
	if k := got["reviewer"]; k.Max != 2 || k.Model != "opus" || k.Context != 200_000 || !k.Worktree {
		t.Errorf("reviewer is %+v, not kinds/reviewer.toml's", k)
	}
	if k := got["scout"]; k.Max != 4 || k.Summary == "" || k.Worktree {
		t.Errorf("scout is %+v, not kinds/scout.toml's", k)
	}
	hub, _ := f.Agent("hub")
	if hub.Model != "opus" || hub.Effort != "high" || hub.Context != 400_000 {
		t.Errorf("hub is %s, %s, %d, not agents/hub.toml's", hub.Model, hub.Effort, hub.Context)
	}
}

// A state's ask may name a kind that has only a file in kinds/.
//
// What it costs when this fails: a roster whose phase lets a kind ask is
// refused, though the kind is declared where v0.4.0 says it goes.
func TestAStateMayAskAKindOfKindsFolder(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	if err := os.Mkdir(filepath.Join(dir, domainroster.KindsDir), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, domainroster.KindsDir, "scout.md"), []byte("# Scout\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	b := []byte(top + "[phase]\nrepo = \"acme/hq\"\nfile = \"phase.json\"\n[states.night]\nunattended = true\nask = [\"scout\"]\n" + hubOnly)
	f, err := ParseRoster(filepath.Join(dir, domainroster.FileName), b)
	if err != nil {
		t.Fatalf("an ask of kinds/scout.md: %v", err)
	}
	if len(f.Kinds) != 1 || f.Kinds[0].Name != "scout" {
		t.Errorf("kinds %+v, want scout alone", f.Kinds)
	}
}
