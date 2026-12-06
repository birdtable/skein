package jobs

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// A job started in a folder under an agent's worktree names the
// agent, not "pid N", so other projects' leads see whose run holds the slot.
//
// What it costs when this fails: skein job lists the holder of the heavy-test
// slot as a bare pid and nobody knows whom to ask.
func TestWhereNamesTheAgentFromAFolderUnderItsWorktree(t *testing.T) {
	data := t.TempDir()
	wt := filepath.Join(data, "skein", "skein", "agents", "e2e")
	sub := filepath.Join(wt, "e2e", "deep")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	get := paths.Dirs{Data: filepath.Join(data, "skein")}
	for name, dir := range map[string]string{"the worktree": wt, "a subfolder": filepath.Join(wt, "e2e"), "a deeper one": sub} {
		p, a, ok := Where(get, dir)
		if !ok || p != "skein" || a != "e2e" {
			t.Errorf("%s: got %q/%q ok=%v, want skein/e2e", name, p, a, ok)
		}
	}
	for name, dir := range map[string]string{
		"the agents folder": filepath.Join(data, "skein", "skein", "agents"),
		"a project":         filepath.Join(data, "skein", "skein"),
		"another place":     t.TempDir(),
		"a sibling folder":  filepath.Join(data, "skein", "skein", "other", "e2e"),
	} {
		if p, a, ok := Where(get, dir); ok {
			t.Errorf("%s: got %q/%q, want none", name, p, a)
		}
	}
}
