package engineclient

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/engine/host/process"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// exportingKeeper is the engine's keeper with an export that records what
// it is asked.
type exportingKeeper struct {
	*process.Fleets
	asked chan string
}

func (k exportingKeeper) Export(_ context.Context, fleet, name string) (spec.EngineExported, error) {
	k.asked <- fleet + " " + name
	if fleet != "acme" {
		return spec.EngineExported{}, door.ErrNotOwned
	}
	return spec.EngineExported{Folder: "/acme/exports/" + name, Tables: []spec.ExportedTable{{Name: "events", File: "events.parquet", Rows: 2}}}, nil
}

// An export asked of the door reaches the keeper with its fleet and name,
// and the folder and tables come back; a name with a path in it is refused
// and asks nothing, and a fleet not owned is the engine's refusal.
//
// What it costs when this fails: an export written outside the database's
// exports folder, or a person told an export was made that was not.
func TestTheClientAsksForAnExport(t *testing.T) {
	t.Parallel()
	state := testkit.ShortDir(t)
	k := exportingKeeper{Fleets: process.NewFleets(time.Now), asked: make(chan string, 4)}
	d, err := door.Open(t.Context(), door.Dir(state), k)
	if errors.Is(err, door.ErrNotHere) {
		t.Skip("this system has no Unix socket, and the door says so") //nolint:forbidigo // Windows has no Unix socket; the refusal is what it gives
	}
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Serve(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	if err := door.Record(state, d.Addr()); err != nil { // where the Engine records it
		t.Fatal(err)
	}
	c := AtSocket(state)

	got, err := c.Export(t.Context(), "acme", "first")
	want := spec.EngineExported{Contract: spec.ContractVersion, Folder: "/acme/exports/first", Tables: []spec.ExportedTable{{Name: "events", File: "events.parquet", Rows: 2}}}
	if err != nil || !reflect.DeepEqual(got, want) || <-k.asked != "acme first" {
		t.Fatalf("Export: %+v, %v", got, err)
	}
	for _, bad := range []string{"../out", "a/b", ".", ""} {
		if _, err := c.Export(t.Context(), "acme", bad); err == nil || !strings.Contains(err.Error(), "one folder's name") {
			t.Errorf("Export(%q): %v, want the engine's refusal", bad, err)
		}
	}
	if len(k.asked) != 0 {
		t.Errorf("a refused export reached the keeper: %s", <-k.asked)
	}
	if _, err := c.Export(t.Context(), "tidy", "first"); err == nil || !strings.Contains(err.Error(), "not owned") {
		t.Errorf("an export of a fleet not owned: %v, want the engine's refusal", err)
	}
}
