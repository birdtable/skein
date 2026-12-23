package lifecycle

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/facts/configrecord"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A Host is given the version a start of the same config keeps.
//
// What it costs when this fails: a Host that holds a configuration no
// start ever recorded, so what it runs can't be looked up.
func TestGivenNamesTheVersionARecordKeeps(t *testing.T) {
	t.Parallel()
	e := started("builder-2")
	rec := NewRecorder(wired{probed{version: "2.1.330"}})
	d := paths.Dirs{State: isolate.TempDir(t)}
	if err := rec.Record(t.Context(), d, e); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	got, err := rec.Given(t.Context(), e, at)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := configrecord.Version(t.Context(), d, e.Project, e.Agent, got.Version); err != nil {
		t.Errorf("no kept version %q: %v", got.Version, err)
	}
	var back roster.Effective
	if err := json.Unmarshal(got.Effective, &back); err != nil || back.Model != e.Model {
		t.Errorf("effective %s: %v", got.Effective, err)
	}
	if got.Agent != "builder-2" || !got.At.Equal(at) {
		t.Errorf("given %q at %v", got.Agent, got.At)
	}
}
