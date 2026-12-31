package engineclient

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"
	"github.com/birdtable/skein/internal/kernel/spec"
	kepttest "github.com/birdtable/skein/internal/kernel/spec/contract"
)

func (k *rowsKeeper) Room() (spec.MachineRoom, error) { return k, nil }

func (k *rowsKeeper) Sizes() (spec.DatabaseSizeReader, error) { return k, nil }

func (*rowsKeeper) DatabaseSchemas(context.Context) ([]spec.HeldSchema, error) {
	return heldSchemas(), nil
}

func heldSchemas() []spec.HeldSchema {
	return []spec.HeldSchema{
		{Database: "machine", Open: true, Schema: spec.DatabaseSchema{Version: 5, Tables: 12, Views: 1}},
		{Database: "fleet-acme"},
		{Database: "fleet-tidy", Open: true, Unread: "the disk is away"},
	}
}

// The client over the socket keeps the room's contract the machine's
// database keeps, so a holding is not lost or changed on the way, and a
// socket nothing listens on is ErrEngineDown on each of its calls.
//
// What it costs when this fails: a Host counts memory or a job slot its
// agents no longer hold, or misses one they do, and starts too many or
// none.
func TestTheClientKeepsTheRoomContract(t *testing.T) {
	t.Parallel()
	kepttest.MachineRoom(t, func(t *testing.T) spec.MachineRoom {
		t.Helper()
		return keptClient(t)
	})
	down := AtSocket(testkit.ShortDir(t))
	h := spec.RoomHolding{Machine: "box", Resource: spec.RoomLogin, Holder: "hub", Amount: 1, Since: time.Date(2026, 12, 7, 3, 0, 0, 0, time.UTC)}
	_, read := down.RoomHeld(t.Context(), "box")
	for call, err := range map[string]error{
		"HoldRoom":    down.HoldRoom(t.Context(), h),
		"ReleaseRoom": down.ReleaseRoom(t.Context(), "box", spec.RoomLogin, "hub"),
		"RoomHeld":    read,
	} {
		if !errors.Is(err, spec.ErrEngineDown) {
			t.Errorf("%s with nothing listening: %v, want ErrEngineDown", call, err)
		}
	}
}

// The client reads the databases' sizes through the door, none kept being
// an empty read, and a socket nothing listens on is ErrEngineDown, never
// an empty read.
//
// What it costs when this fails: doctor says no database grows while the
// Engine is down, an unread growth read as none.
func TestTheClientReadsTheDatabasesSizes(t *testing.T) {
	t.Parallel()
	since := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	got, err := keptClient(t).DatabaseSizes(t.Context(), "box", since)
	if err != nil || len(got) != 0 {
		t.Errorf("none kept: %+v (%v), want an empty read", got, err)
	}
	if _, err := AtSocket(testkit.ShortDir(t)).DatabaseSizes(t.Context(), "box", since); !errors.Is(err, spec.ErrEngineDown) {
		t.Errorf("nothing listening: %v, want ErrEngineDown", err)
	}
}

// The client reads each database's layout through the door as the Engine
// says it, one that is not open among them, and a socket nothing listens on
// is ErrEngineDown.
//
// What it costs when this fails: doctor says a database that is not open
// holds 0 tables, or says nothing of the databases while the Engine is down.
func TestTheClientReadsTheDatabasesSchemas(t *testing.T) {
	t.Parallel()
	got, err := keptClient(t).DatabaseSchemas(t.Context())
	if err != nil || !slices.Equal(got, heldSchemas()) {
		t.Errorf("%+v (%v), want %+v", got, err, heldSchemas())
	}
	if _, err := AtSocket(testkit.ShortDir(t)).DatabaseSchemas(t.Context()); !errors.Is(err, spec.ErrEngineDown) {
		t.Errorf("nothing listening: %v, want ErrEngineDown", err)
	}
}
