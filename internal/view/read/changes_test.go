package read_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/projectscope"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/projectfake"
	"github.com/birdtable/skein/internal/registry"
	"github.com/birdtable/skein/internal/tooling/readtest"
	"github.com/birdtable/skein/internal/view/read"
)

// /api/v1/events asks for the signatures every few seconds per open
// page, and reads the registry and each roster again only when a stat says
// one changed: the registry's rows, the state folder, or the roster.
//
// What it costs when this fails: every open tab parses every skein.toml
// on the machine every 2 s, for as long as the page is open.
func TestTheLiveUpdateReadsARosterAgainOnlyWhenItChanged(t *testing.T) {
	cfg := readtest.Config(t)
	cfg.Dirs.State = t.TempDir()
	roster := filepath.Join(t.TempDir(), "skein.toml")
	if err := os.WriteFile(roster, []byte("project = \"acme\"\nskein = \"0.1\"\n\n[agents]\nhub = { kind = \"lead\" }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	reads := 0
	cfg.Projects = func() ([]projectscope.Project, error) {
		reads++
		return []projectscope.Project{projectscope.Open(cfg.Dirs, registry.Entry{Name: "acme", File: roster})}, nil
	}
	r := read.New(cfg)
	r.Signatures()
	r.Signatures()
	if reads != 1 {
		t.Errorf("two ticks with nothing changed read the registry %d times, want 1", reads)
	}
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(roster, later, later); err != nil {
		t.Fatal(err)
	}
	r.Signatures()
	if reads != 2 {
		t.Errorf("a roster written since: %d reads, want 2", reads)
	}
	if err := projectfake.At(cfg.Dirs.State).PutProject(t.Context(), spec.ProjectEntry{Name: "acme", File: roster, Registered: time.Now()}); err != nil {
		t.Fatal(err)
	}
	r.Signatures()
	if reads != 3 {
		t.Errorf("a registry written since: %d reads, want 3", reads)
	}
}

// A window is capped at Claude's cleanupPeriodDays,
// 30 by default: the page's widest, 30 days, is answered, and anything
// wider is a 400 with the cap, never a read of every transcript there is.
//
// What it costs when this fails: one request for a year of an agent reads
// every transcript the machine holds, and the view stops answering.
func TestAWindowIsCappedAtWhatTranscriptsHold(t *testing.T) {
	r := read.New(readtest.Config(t))
	bg := context.Background()
	if _, err := r.Agent(bg, "acme", "hub", read.Window{From: readtest.Now.AddDate(0, 0, -30), To: readtest.Now}); err != nil {
		t.Errorf("30 days, the page's widest: %v", err)
	}
	_, err := r.Agent(bg, "acme", "hub", read.Window{From: readtest.Now.AddDate(0, 0, -31), To: readtest.Now})
	if !errors.Is(err, read.ErrBadRequest) || !strings.Contains(err.Error(), "at most 30 days") {
		t.Errorf("31 days: %v, want a bad request with the cap", err)
	}
}
