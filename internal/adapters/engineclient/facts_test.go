package engineclient

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	transcriptfact "github.com/birdtable/skein/internal/kernel/fact"
	"github.com/birdtable/skein/internal/kernel/spec"
	kepttest "github.com/birdtable/skein/internal/kernel/spec/contract"
)

// The client over the socket keeps the facts' contract the fleet's
// database keeps, a fleet whose database keeps none is ErrNoFacts, and a
// socket nothing listens on is ErrEngineDown on each call.
//
// What it costs when this fails: the view's transcripts are read again from
// their start on every process, or a feeder takes a dead engine for an
// empty record.
func TestTheClientKeepsTheFactRowsContract(t *testing.T) {
	t.Parallel()
	kepttest.FactRows(t, func(t *testing.T) spec.FactRows {
		t.Helper()
		return keptClient(t)
	})
	down := AtSocket(testkit.ShortDir(t))
	id := transcriptfact.Named("", "/srv/acme/.claude/projects/a/s.jsonl", 3, []byte("{}\n"))
	id.Machine = "box"
	bare := keptClient(t)
	_, _, held := bare.FactsHeld(t.Context(), "bare", id, spec.FactRead{})
	_, put := bare.PutFacts(t.Context(), "bare", nil, nil)
	for call, err := range map[string]error{"FactsHeld": held, "PutFacts": put} {
		if !errors.Is(err, spec.ErrNoFacts) {
			t.Errorf("%s of a fleet that keeps no facts: %v, want ErrNoFacts", call, err)
		}
	}
	_, _, held = down.FactsHeld(t.Context(), "acme", id, spec.FactRead{})
	_, put = down.PutFacts(t.Context(), "acme", nil, nil)
	for call, err := range map[string]error{"FactsHeld": held, "PutFacts": put} {
		if !errors.Is(err, spec.ErrEngineDown) {
			t.Errorf("%s with nothing listening: %v, want ErrEngineDown", call, err)
		}
	}
}

// A put of facts is given the bound of a write, spec.EngineWriteWait, not
// the Timeout of a call the engine answers from memory: the engine's writer
// takes it in below every request, so a loaded machine takes seconds over
// it. A read of where a file is held keeps Timeout.
//
// What it costs when this fails: a put the engine is still writing is given
// up on a busy machine, and its notes wait PutHold and are sent again.
func TestAPutOfFactsWaitsAsAWriteDoes(t *testing.T) {
	t.Parallel()
	for call, tc := range map[string]struct {
		do   func(Client) error
		want time.Duration
	}{
		"PutFacts": {func(c Client) error { _, err := c.PutFacts(t.Context(), "acme", nil, nil); return err }, spec.EngineWriteWait},
		"FactsHeld": {func(c Client) error {
			_, _, err := c.FactsHeld(t.Context(), "acme", transcriptfact.FileID{}, spec.FactRead{})
			return err
		}, Timeout},
	} {
		d := &bounds{}
		if err := tc.do(New("engine.sock", d)); !errors.Is(err, spec.ErrEngineDown) {
			t.Errorf("%s through a dial nothing answers: %v, want ErrEngineDown", call, err)
		}
		if len(d.given) != 1 || d.given[0] != tc.want {
			t.Errorf("%s was given %v, want one dial bound by %v", call, d.given, tc.want)
		}
	}
}

// bounds is a LocalDialer that keeps the bound of each call it is asked to
// dial for and reaches nothing.
type bounds struct {
	mu    sync.Mutex
	given []time.Duration
}

func (b *bounds) Local(ctx context.Context, addr string) (net.Conn, error) {
	if d, ok := boundOf(ctx); ok {
		b.mu.Lock()
		b.given = append(b.given, d)
		b.mu.Unlock()
	}
	return nil, fmt.Errorf("%w: %s", ErrNotRunning, addr)
}

func (b *bounds) Until(ctx context.Context, addr string, _ time.Time) (net.Conn, error) {
	return b.Local(ctx, addr)
}
