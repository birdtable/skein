package edges

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/contract"
)

// What it costs when this fails: what an agent holds of the machine is not
// carried to the Engine, or its failure is lost.
func TestTheRoomWrapperCarriesEachCall(t *testing.T) { //nolint:paralleltest // serial: freshLinks swaps the package's links
	freshLinks(t)
	events := 0
	rec := &Recorder{Project: "acme", Append: func(spool.Event) error { events++; return nil }}
	ctx := context.Background()
	inner := &contract.Kept{}
	room, err := WrapMachineRoom(inner, rec, EngineDoorLink())
	if err != nil {
		t.Fatal(err)
	}
	holder := spec.RoomHolder("acme", "hub")
	if err := room.HoldRoom(ctx, spec.RoomHolding{Machine: "box", Resource: spec.RoomLogin, Holder: holder, Project: "acme", Amount: 1, Since: time.Unix(1, 0)}); err != nil {
		t.Fatal(err)
	}
	if got, err := room.RoomHeld(ctx, "box"); err != nil || len(got) != 1 {
		t.Errorf("held %+v, %v", got, err)
	}
	if err := room.ReleaseRoom(ctx, "box", spec.RoomLogin, holder); err != nil {
		t.Fatal(err)
	}
	if events != 3 {
		t.Errorf("%d events, want one a call", events)
	}
	inner.Down = spec.ErrEngineDown
	if _, err := room.RoomHeld(ctx, "box"); !errors.Is(err, spec.ErrEngineDown) {
		t.Errorf("got %v", err)
	}
}
