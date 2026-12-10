package engineclient

import (
	"context"
	"errors"
	"testing"

	"github.com/birdtable/go-testkit"

	noticefake "github.com/birdtable/skein/internal/adapters/notice/fake"
	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
	suite "github.com/birdtable/skein/internal/kernel/spec/contract"
)

// The notices go through the engine's socket and keep the contract the
// fleet's database keeps: a second row on a key is ErrNoticeExists on this
// side too, so the decision's once holds across the socket. With no engine
// a round reads nothing, and so tells nothing.
//
// What it costs when this fails: a refused second row reads as a failed
// call, and the round that sees it tells the person again.
func TestTheNoticesKeepTheirContractAcrossTheSocket(t *testing.T) {
	t.Parallel()
	suite.Notices(t, func(t *testing.T) spec.Notices {
		t.Helper()
		state := testkit.ShortDir(t)
		d, err := door.Open(t.Context(), door.Dir(state), everyFleet{&rowsKeeper{Notices: noticefake.New()}})
		if errors.Is(err, door.ErrNotHere) {
			t.Skip("this system has no Unix socket, and the door says so") //nolint:forbidigo // Windows has no Unix socket; the refusal is what it gives
		}
		if err != nil {
			t.Fatal(err)
		}
		if err := door.Record(state, d.Addr()); err != nil { // where the Engine records it
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- d.Serve(ctx) }()
		t.Cleanup(func() { cancel(); <-done })
		return AtSocket(state)
	})
	if _, err := AtSocket(testkit.ShortDir(t)).OpenNotices(t.Context(), "acme"); !errors.Is(err, spec.ErrEngineDown) {
		t.Errorf("OpenNotices with no engine: %v, want ErrEngineDown", err)
	}
}

// everyFleet is a keeper that owns every fleet, all of whose rows are one
// keeper's: the notices carry their own fleet's name, and the contract
// writes two.
type everyFleet struct{ *rowsKeeper }

func (k everyFleet) Rows(_ context.Context, fleet string) (door.Rows, error) {
	return k.rowsKeeper, nil
}
