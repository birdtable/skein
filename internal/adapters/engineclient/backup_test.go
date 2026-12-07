package engineclient

import (
	"context"
	"errors"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/engine/host/process"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// backing is the engine's keeper with a backup that records what it is
// asked.
type backing struct {
	*process.Fleets
	asked chan string
}

func (b backing) Backup(_ context.Context, folder string, keep int) []spec.DatabaseBackup {
	b.asked <- folder + " " + strconv.Itoa(keep)
	return []spec.DatabaseBackup{{Database: "machine", Path: folder + "/m"}, {Database: "fleet-acme", Error: "no room"}}
}

// A backup asked of the door reaches the keeper with its folder and keep,
// and each database's entry comes back; a folder that is not absolute, or
// a keep of 0, is refused and asks nothing.
//
// What it costs when this fails: a backup written beside wherever the
// engine was started, or a keep of 0 reaching the removal of old ones.
func TestTheClientAsksForABackup(t *testing.T) {
	t.Parallel()
	state := testkit.ShortDir(t)
	k := backing{Fleets: process.NewFleets(time.Now), asked: make(chan string, 4)}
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

	if held, err := c.Held(t.Context()); err != nil || len(held.Fleets) != 0 {
		t.Fatalf("Held: %+v, %v", held, err)
	}
	folder := testkit.ShortDir(t)
	got, err := c.Backup(t.Context(), folder, 3)
	want := []spec.DatabaseBackup{{Database: "machine", Path: folder + "/m"}, {Database: "fleet-acme", Error: "no room"}}
	if err != nil || !reflect.DeepEqual(got, want) || <-k.asked != folder+" 3" {
		t.Fatalf("Backup: %+v, %v", got, err)
	}
	for _, bad := range []struct {
		folder string
		keep   int
	}{{"backups", 3}, {folder, 0}} {
		if _, err := c.Backup(t.Context(), bad.folder, bad.keep); err == nil || !strings.Contains(err.Error(), "keeps 1 or more") {
			t.Errorf("Backup(%q, %d): %v, want the engine's refusal", bad.folder, bad.keep, err)
		}
	}
	if len(k.asked) != 0 {
		t.Errorf("a refused backup reached the keeper: %s", <-k.asked)
	}
}
