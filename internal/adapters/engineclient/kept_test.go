package engineclient

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
	kepttest "github.com/birdtable/skein/internal/kernel/spec/contract"
)

// keptKeeper is an engine that owns every fleet but "other", its database
// the contract's fake, which rowsKeeper embeds, but "bare"'s, which keeps
// no facts. One call at a time.
type keptKeeper struct{ rowsKeeper }

func (k *keptKeeper) Rows(_ context.Context, fleet string) (door.Rows, error) {
	switch fleet {
	case "other":
		return nil, door.ErrNotOwned
	case "bare":
		return struct{ door.Rows }{k}, nil
	}
	return k, nil
}

// ShownOf is from memory for "bare", whose database is never asked.
func (k *keptKeeper) ShownOf(ctx context.Context, r door.Rows, project string) ([]spec.AgentShown, error) {
	if project == "bare" {
		return []spec.AgentShown{{Agent: "hub"}}, nil
	}
	return k.rowsKeeper.ShownOf(ctx, r, project)
}

// keptClient is a client of a door of its own over a new keptKeeper.
func keptClient(t *testing.T) Client {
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
	if err := door.Record(state, d.Addr()); err != nil { // where the Engine records it
		t.Fatal(err)
	}
	return AtSocket(state)
}

// The client over the socket keeps the two contracts the engine's database
// keeps, so nothing is lost or changed on the way.
func TestTheClientKeepsTheSendAndWaitContracts(t *testing.T) {
	t.Parallel()
	t.Run("sends", func(t *testing.T) {
		t.Parallel()
		kepttest.SendLog(t, func(t *testing.T) spec.SendLog {
			t.Helper()
			return keptClient(t)
		})
	})
	t.Run("app looks", func(t *testing.T) {
		t.Parallel()
		kepttest.AppLooks(t, func(t *testing.T) spec.AppLooks {
			t.Helper()
			return keptClient(t)
		})
	})
	t.Run("agents shown", func(t *testing.T) {
		t.Parallel()
		kepttest.ShownAgents(t, func(t *testing.T) spec.ShownAgents {
			t.Helper()
			return keptClient(t)
		})
	})
	t.Run("waits", func(t *testing.T) {
		t.Parallel()
		kepttest.WaitRecord(t, func(t *testing.T) spec.WaitRecord {
			t.Helper()
			return keptClient(t)
		})
	})
}

// What a screen shows is what the engine remembers of the fleet.
//
// What it costs when this fails: each open screen is a read of the fleet's
// database.
func TestWhatIsShownIsAskedOfTheEnginesMemory(t *testing.T) {
	t.Parallel()
	got, err := keptClient(t).AgentsShown(t.Context(), "bare")
	if err != nil || len(got) != 1 || got[0].Agent != "hub" {
		t.Errorf("a fleet the engine remembers shows %+v (%v), want hub, from its memory", got, err)
	}
}

// A fleet the engine does not own is ErrEngineNotOwned on each wait call
// while its send is still counted, and a socket nothing listens on is
// ErrEngineDown on all four.
func TestAKeptCallSaysWhyNothingWasKept(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 7, 8, 0, 0, 0, time.UTC)
	w := spec.Wait{Agent: "builder-2", Repo: "acme/shop", Run: "77", Since: at, Until: at.Add(time.Hour)}
	for name, c := range map[string]struct {
		client Client
		want   error
	}{
		"not owned": {keptClient(t), spec.ErrEngineNotOwned},
		"down":      {AtSocket(testkit.ShortDir(t)), spec.ErrEngineDown},
	} {
		_, count := c.client.CountSend(t.Context(), spec.SendCount{Project: "other", Agent: "hub", To: "builder-2", At: at, Window: time.Minute, Limit: 1})
		_, read := c.client.Waits(t.Context(), "other")
		if name == "down" && !errors.Is(count, c.want) || name == "not owned" && count != nil {
			t.Errorf("%s, count: %v", name, count)
		}
		for call, err := range map[string]error{
			"read":   read,
			"put":    c.client.PutWait(t.Context(), "other", w),
			"remove": c.client.RemoveWait(t.Context(), "other", w),
		} {
			if !errors.Is(err, c.want) {
				t.Errorf("%s, %s: %v, want %v", name, call, err, c.want)
			}
		}
	}
}
