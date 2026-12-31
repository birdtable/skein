package process

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// exports is an Upkeep that exports by saying so, naming the database it was handed; where
// gate is set it says it has begun and waits to be let go on.
type exports struct {
	Upkeep
	o           *opened
	begun, gate chan struct{}
}

func (e exports) Export(_ context.Context, db io.Closer, handed, name string) (spec.EngineExported, error) {
	if e.gate != nil {
		e.begun <- struct{}{}
		<-e.gate
	}
	fleet := db.(fleetDB).name //nolint:forcetypeassert // opened hands out fleetDB alone
	if handed != fleet {
		return spec.EngineExported{}, errors.New("handed " + fleet + "'s database as " + handed + "'s")
	}
	e.o.say("export " + fleet + " as " + name)
	return spec.EngineExported{Folder: "/" + fleet + "/exports/" + name, Tables: []spec.ExportedTable{{Name: "events", File: "events.parquet", Rows: 2}}}, nil
}

// exporting is a keeper owning each fleet named, its databases opened by o
// and exported by e.
func exporting(t *testing.T, o *opened, e Upkeep, names ...string) *Fleets {
	t.Helper()
	f := NewFleets(time.Now)
	f.upkeep = e
	f.open = func(name string) (FleetDatabase, error) { return o.Fleet(t.Context(), name) }
	roster := filepath.Join(isolate.TempDir(t), "skein.toml")
	if err := os.WriteFile(roster, []byte("fleet = \"acme\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, n := range names {
		if _, err := f.Own(spec.Fleet{Name: n, File: roster}); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

// An export reaches the database of the fleet it names and no other, and a
// fleet not owned, a name that is no project's, or an engine with nothing
// to export with is refused, saying which.
//
// What it costs when this fails: a person is handed another fleet's rows,
// or an export the engine never made.
func TestAnExportReachesItsFleetsDatabaseAlone(t *testing.T) {
	t.Parallel()
	o := &opened{}
	f := exporting(t, o, exports{o: o}, "acme", "tidy")
	got, err := f.Export(t.Context(), "tidy", "first")
	if err != nil || filepath.ToSlash(got.Folder) != "/tidy/exports/first" || !slices.Contains(o.said(), "export tidy as first") || slices.Contains(o.said(), "export acme as first") {
		t.Fatalf("Export: %+v, %v, said %v", got, err, o.said())
	}
	for fleet, want := range map[string]error{"other": door.ErrNotOwned, "../acme": door.ErrInvalid} {
		if _, err := f.Export(t.Context(), fleet, "first"); !errors.Is(err, want) {
			t.Errorf("Export(%q): %v, want %v", fleet, err, want)
		}
	}
	none := exporting(t, o, nil, "acme")
	if _, err := none.Export(t.Context(), "acme", "first"); err == nil {
		t.Error("an engine with nothing to export with answered an export")
	}
}

// While an export runs, the fleet's rows are still reached, and a let-go
// closes the database only after the export has ended.
//
// What it costs when this fails: writes stop for as long as an export
// takes, or a database is closed under its own export.
func TestALetGoWaitsForAnExportAndWritesDoNot(t *testing.T) {
	t.Parallel()
	o := &opened{}
	e := exports{o: o, begun: make(chan struct{}, 1), gate: make(chan struct{})}
	f := exporting(t, o, e, "acme")
	done := make(chan error, 1)
	go func() { _, err := f.Export(t.Context(), "acme", "first"); done <- err }()
	<-e.begun
	if _, err := f.Rows(context.Background(), "acme"); err != nil {
		t.Fatalf("a fleet's rows during an export: %v", err)
	}
	gone := make(chan error, 1)
	go func() { _, err := f.LetGo("acme"); gone <- err }()
	select {
	case err := <-gone:
		t.Fatalf("the let-go ended while the export still ran: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	close(e.gate)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := <-gone; err != nil {
		t.Fatal(err)
	}
	log := o.said()
	if exported, closed := slices.Index(log, "export acme as first"), slices.Index(log, "close acme"); exported < 0 || closed < exported {
		t.Errorf("the database closed before its export ended: %v", log)
	}
}
