package legacy

import (
	"encoding/json"
	"os"
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/config"
	"github.com/birdtable/skein/internal/facts/configrecord"
)

// A session started before the id was widened, over a copy of a state
// folder: the same configuration is no drift, a real change still is one and
// is named, and the stored file is not written.
//
// What it costs when this fails: an upgrade shows every running agent as
// drifted, or hides a change that is real.
func TestLegacyIDs(t *testing.T) {
	t.Parallel()
	const started, wide = "a1b2c3d4e5f6", "a1b2c3d4e5f60718"
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("testdata/statecopy/config")); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile("testdata/statecopy/config/" + started + ".json")
	if err != nil {
		t.Fatal(err)
	}
	c, err := configrecord.Stored(dir, started)
	if err != nil {
		t.Fatal(err)
	}
	var old config.Effective
	if err := json.Unmarshal(c.Effective, &old); err != nil {
		t.Fatal(err)
	}
	if !Is(c.ID) || Is(wide) {
		t.Errorf("legacy: %q %v, %q %v", c.ID, Is(c.ID), wide, Is(wide))
	}

	if Changed(started, wide, old.Hash) {
		t.Error("the same configuration is drift")
	}
	now := old
	now.Model, now.Hash = "sonnet", "0f1e2d3c4b5a"
	if !Changed(started, "0f1e2d3c4b5a6978", now.Hash) {
		t.Error("a real change is no drift")
	}
	var fields []string
	for _, ch := range config.Diff(old, now) {
		fields = append(fields, ch.Field)
	}
	if !slices.Equal(fields, []string{"model"}) {
		t.Errorf("changed fields %q, want model", fields)
	}

	// a 16-hex start is compared by the id, never the digest
	if Changed(wide, wide, "0f1e2d3c4b5a") || !Changed(wide, "0f1e2d3c4b5a6978", old.Hash) {
		t.Error("a 16-hex start is not compared by its id")
	}
	if Changed("", wide, old.Hash) || Changed(started, wide, "") {
		t.Error("an unread id is drift")
	}
	after, err := os.ReadFile(dir + "/" + started + ".json")
	if err != nil || string(after) != string(before) {
		t.Errorf("the stored file changed: %v", err)
	}
}
