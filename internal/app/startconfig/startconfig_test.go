package startconfig_test

import (
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/app/startconfig"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/facts/configrecord"
	"github.com/birdtable/skein/internal/kernel/paths"
	acmeset "github.com/birdtable/skein/internal/tooling/fixtures"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A start's config reads back as the config it was, by its agent and by its
// hash, and nothing differs between the two. An agent no start recorded is
// ErrNotStarted, and a config of another schema is refused, never read as
// this one's.
//
// What it costs when this fails: every agent reads as changed since its
// start, or a config an older build kept is compared by fields it never had.
func TestAStartsConfigReadsBackAsItWas(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)} // the configs are held in memory by state folder: a folder of this run's own
	tr, err := rostertree.Load(rostertree.Paths{Roster: filepath.Join(acmeset.Project("acme"), "skein.toml"), Dirs: d})
	if err != nil {
		t.Fatal(err)
	}
	e, err := tr.Resolve("web-builder")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := startconfig.Started(t.Context(), d, "acme", "web-builder"); !errors.Is(err, startconfig.ErrNotStarted) {
		t.Fatalf("before any start: %v", err)
	}
	if err := startconfig.Record(t.Context(), d, e, "--model"); err != nil {
		t.Fatal(err)
	}
	last, err := startconfig.Started(t.Context(), d, "acme", "web-builder")
	if err != nil {
		t.Fatal(err)
	}
	kept, err := startconfig.Stored(t.Context(), d, "acme", "web-builder", e.Hash)
	if err != nil || !reflect.DeepEqual(kept, last) {
		t.Errorf("by its hash %+v (%v), by its agent %+v", kept, err, last)
	}
	if last.Hash != e.Hash || last.Digested() != e.Hash || len(roster.Diff(last, e)) != 0 {
		t.Errorf("read back as %s, which digests to %s and differs in %+v; recorded as %s", last.Hash, last.Digested(), roster.Diff(last, e), e.Hash)
	}
	if err := configrecord.Record(t.Context(), d, configrecord.Start{Project: "acme", Agent: "web-builder", Hash: "0123456789ab", Body: []byte(`{"schema":99}`)}); err != nil {
		t.Fatal(err)
	}
	if _, err := startconfig.Started(t.Context(), d, "acme", "web-builder"); err == nil || !strings.Contains(err.Error(), "config 0123456789ab is schema 99, and this build reads 1") {
		t.Errorf("a config of another schema: %v", err)
	}
}

// A start's hash against the roster now: the same is no drift, a stored
// older config names its changed fields with what each takes, and no hash
// or no stored config is unread, never current.
func TestDriftNamesTheChangedFields(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	tr, err := rostertree.Load(rostertree.Paths{Roster: filepath.Join(acmeset.Project("acme"), "skein.toml"), Dirs: d})
	if err != nil {
		t.Fatal(err)
	}
	now, err := tr.Resolve("web-builder")
	if err != nil {
		t.Fatal(err)
	}
	if d := startconfig.DriftOf(t.Context(), tr, "web-builder", now.Hash); d.Changed() || d.Unread != "" {
		t.Errorf("%+v", d)
	}
	old := now
	old.Context, old.Summary = 300_000, "the old line"
	old.Hash = old.Digested()
	if err := startconfig.Record(t.Context(), d, old); err != nil {
		t.Fatal(err)
	}
	dr := startconfig.DriftOf(t.Context(), tr, "web-builder", old.Hash)
	if !dr.Changed() || strings.Join(dr.Fields(), "; ") != "summary (next compaction); context (restart, resume)" {
		t.Errorf("%+v %v", dr, dr.Fields())
	}
	if d := startconfig.DriftOf(t.Context(), tr, "web-builder", ""); d.Changed() || !strings.Contains(d.Unread, roster.ConfigEnv) {
		t.Errorf("%+v", d)
	}
	if d := startconfig.DriftOf(t.Context(), tr, "web-builder", "0123456789ab"); !d.Changed() || !strings.Contains(d.Unread, "not stored") {
		t.Errorf("%+v", d)
	}
	if d := startconfig.DriftOf(t.Context(), tr, "nobody", "0123456789ab"); d.Unread == "" {
		t.Error("an agent that no longer resolves")
	}
}
