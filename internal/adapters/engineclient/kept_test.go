package engineclient

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/birdtable/go-testkit/testkit"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/contract"
)

// keptKeeper is an engine that owns every fleet but "other", its database
// the contract's fake, which rowsKeeper embeds. One call at a time.
type keptKeeper struct{ rowsKeeper }

func (k *keptKeeper) Rows(fleet string) (door.Rows, error) {
	if fleet == "other" {
		return nil, door.ErrNotOwned
	}
	return k, nil
}

// served is a client of a door of its own over a new keptKeeper.
func served(t *testing.T) Client {
	t.Helper()
	state := testkit.ShortDir(t)
	d, err := door.Open(t.Context(), door.Dir(state), &keptKeeper{})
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
	return AtSocket(state)
}

// The client over the socket keeps the two contracts the engine's database
// keeps, so nothing is lost or changed on the way.
func TestTheClientKeepsTheSendAndWaitContracts(t *testing.T) {
	t.Parallel()
	t.Run("sends", func(t *testing.T) {
		t.Parallel()
		contract.SendLog(t, func(t *testing.T) spec.SendLog {
			t.Helper()
			return served(t)
		})
	})
	t.Run("waits", func(t *testing.T) {
		t.Parallel()
		contract.WaitRecord(t, func(t *testing.T) spec.WaitRecord {
			t.Helper()
			return served(t)
		})
	})
}

// A fleet the engine does not own is ErrEngineNotOwned on each of the four
// calls, and a socket nothing listens on ErrEngineDown.
func TestAKeptCallSaysWhyNothingWasKept(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 7, 8, 0, 0, 0, time.UTC)
	w := spec.Wait{Agent: "builder-2", Repo: "acme/shop", Run: "77", Since: at, Until: at.Add(time.Hour)}
	for name, c := range map[string]struct {
		client Client
		want   error
	}{
		"not owned": {served(t), spec.ErrEngineNotOwned},
		"down":      {AtSocket(testkit.ShortDir(t)), spec.ErrEngineDown},
	} {
		_, count := c.client.CountSend(t.Context(), spec.SendCount{Project: "other", Agent: "hub", To: "builder-2", At: at, Window: time.Minute, Limit: 1})
		_, read := c.client.Waits(t.Context(), "other")
		for call, err := range map[string]error{
			"count": count, "read": read,
			"put":    c.client.PutWait(t.Context(), "other", w),
			"remove": c.client.RemoveWait(t.Context(), "other", w),
		} {
			if !errors.Is(err, c.want) {
				t.Errorf("%s, %s: %v, want %v", name, call, err, c.want)
			}
		}
	}
}
