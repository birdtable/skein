package engineclient

import (
	"errors"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"
	"github.com/birdtable/skein/internal/kernel/spec"
	kepttest "github.com/birdtable/skein/internal/kernel/spec/contract"
)

func (k *rowsKeeper) Room() (spec.MachineRoom, error) { return k, nil }

func (k *rowsKeeper) Sizes() (spec.DatabaseSizes, error) { return k, nil }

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
