package edges

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// stubBackups is an EngineBackups that answers what the test sets.
type stubBackups struct{ err error }

func (s stubBackups) Held(context.Context) (spec.EngineFleets, error) {
	return spec.EngineFleets{Contract: spec.ContractVersion}, s.err
}

func (s stubBackups) Backup(_ context.Context, folder string, _ int) ([]spec.DatabaseBackup, error) {
	return []spec.DatabaseBackup{{Database: "machine", Path: folder}}, s.err
}

func (s stubBackups) Last(_ context.Context, folder string) ([]spec.DatabaseBackup, error) {
	return []spec.DatabaseBackup{{Database: "machine", Path: folder}}, s.err
}

// The wrapped backup returns what the bare one returns, and appends one
// edge event per request.
//
// What it costs when this fails: a backup the edges do not show.
func TestWrapEngineBackups(t *testing.T) { //nolint:paralleltest // serial: freshLinks swaps the package's links
	freshLinks(t)
	inner := stubBackups{err: spec.ErrEngineDown}
	var got []spool.Event
	rec := &Recorder{Project: "acme", Append: func(e spool.Event) error { got = append(got, e); return nil }}
	w, err := WrapEngineBackups(inner, rec, EngineDoorLink())
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	wh, werr := w.Held(ctx)
	ih, ierr := inner.Held(ctx)
	wb, werr2 := w.Backup(ctx, "/box/backups", 2)
	ib, ierr2 := inner.Backup(ctx, "/box/backups", 2)
	if !reflect.DeepEqual(wh, ih) || !errors.Is(werr, ierr) || !reflect.DeepEqual(wb, ib) || !errors.Is(werr2, ierr2) {
		t.Fatal("a request returned another result than the client's")
	}
	wl, werr3 := w.Last(ctx, "/box/backups")
	il, ierr3 := inner.Last(ctx, "/box/backups")
	if !reflect.DeepEqual(wl, il) || !errors.Is(werr3, ierr3) {
		t.Fatal("what a folder holds is another answer than the client's")
	}
	if len(got) != 3 || got[2].Kind != "skein.edge.engineclient.backups" || got[0].Kind != "skein.edge.engineclient.fleets" || got[1].Kind != "skein.edge.engineclient.backup" {
		t.Errorf("events %+v, want fleets, backup, then backups", got)
	}
}
