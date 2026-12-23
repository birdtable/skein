package config

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// A start's hash against the roster now: the same is no drift, a stored
// older config names its changed fields with what each takes, and no hash
// or no stored config is unread, never current.
func TestDriftNamesTheChangedFields(t *testing.T) {
	d := paths.Dirs{State: t.TempDir()}
	tr, err := Load(Paths{Roster: "testdata/acme/skein.toml", Machine: "testdata/xdg/skein/machine.toml", Dirs: d})
	if err != nil {
		t.Fatal(err)
	}
	now, err := tr.Resolve("web-builder")
	if err != nil {
		t.Fatal(err)
	}
	if d := DriftOf(t.Context(), tr, "web-builder", now.Hash); d.Changed() || d.Unread != "" {
		t.Errorf("%+v", d)
	}
	old := now
	old.Context, old.Summary = 300_000, "the old line"
	old.Hash = old.Digested()
	if err := Record(t.Context(), d, old); err != nil {
		t.Fatal(err)
	}
	dr := DriftOf(t.Context(), tr, "web-builder", old.Hash)
	if !dr.Changed() || strings.Join(dr.Fields(), "; ") != "summary (next compaction); context (restart, resume)" {
		t.Errorf("%+v %v", dr, dr.Fields())
	}
	if d := DriftOf(t.Context(), tr, "web-builder", ""); d.Changed() || !strings.Contains(d.Unread, EnvVar) {
		t.Errorf("%+v", d)
	}
	if d := DriftOf(t.Context(), tr, "web-builder", "0123456789ab"); !d.Changed() || !strings.Contains(d.Unread, "not stored") {
		t.Errorf("%+v", d)
	}
	if d := DriftOf(t.Context(), tr, "nobody", "0123456789ab"); d.Unread == "" {
		t.Error("an agent that no longer resolves")
	}
	if (Effective{}).MessageLimit() != DefaultMessageMax || (Effective{MessageMax: 3}).MessageLimit() != 3 {
		t.Error("MessageLimit")
	}
}
