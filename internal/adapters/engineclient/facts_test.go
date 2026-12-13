package engineclient

import (
	"context"
	"errors"
	"io"
	"net"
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

// A put of facts waits as a write does, spec.EngineWriteWait, not the
// Timeout a call answered from memory is given: the engine's writer takes
// it in below every request, so a loaded machine takes seconds over it.
// Through a socket that never answers, a caller's bound past Timeout is the
// one the put waits out.
//
// What it costs when this fails: a put the engine is still writing is given
// up on a busy machine, and its notes wait PutHold and are sent again.
func TestAPutOfFactsWaitsAsAWriteDoes(t *testing.T) {
	t.Parallel()
	bound := Timeout + 500*time.Millisecond
	ctx, cancel := context.WithTimeout(t.Context(), bound)
	defer cancel()
	began := time.Now()
	_, err := New("engine.sock", silent{t}).PutFacts(ctx, "acme", nil, nil)
	if took := time.Since(began); !errors.Is(err, context.DeadlineExceeded) || took < bound {
		t.Errorf("PutFacts through a socket that never answers: %v after %v, want the caller's %v waited out", err, took, bound)
	}
}

// silent is a LocalDialer whose every dial reaches a socket that reads
// what it is sent and never answers.
type silent struct{ t *testing.T }

func (s silent) Local(context.Context, string) (net.Conn, error) {
	ours, theirs := net.Pipe()
	go func() { _, _ = io.Copy(io.Discard, theirs) }()
	s.t.Cleanup(func() { _ = theirs.Close() })
	return ours, nil
}

func (s silent) Until(ctx context.Context, addr string, _ time.Time) (net.Conn, error) {
	return s.Local(ctx, addr)
}
