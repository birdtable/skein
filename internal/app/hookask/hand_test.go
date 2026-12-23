package hookask

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A handed ask's error, rebuilt from what the variable carries, keeps its
// text and is each sentinel the ask's error was, restarting still a kind of
// down, so skein's hook takes the branch the live error would.
//
// What it costs when this fails: a tool call the Engine did not answer is
// decided as another failure than it was, and let through or refused for
// the wrong reason (R9).
func TestAHandedErrorIsTheSentinelItWas(t *testing.T) {
	t.Parallel()
	sentinels := []error{ErrPayloadUnread, spec.ErrEngineRestarting, spec.ErrEngineDown, spec.ErrFleetNotSetUp,
		spec.ErrEngineSlow, context.DeadlineExceeded, spec.ErrDoorMismatch, spec.ErrEngineNotAsked}
	for _, s := range sentinels {
		err := fmt.Errorf("asking: %w", s)
		h := Hand("q1", Asked{Err: err, Began: time.Now().Add(-time.Second)}, time.Unix(1700000000, 0))
		back, ok := HandedFrom(h.Encode())
		if !ok {
			t.Fatalf("%v: %q did not read back", s, h.Encode())
		}
		got := back.Err()
		if got.Error() != err.Error() || back.ID != "q1" || !back.By.Equal(time.Unix(1700000000, 0)) || back.Waited < time.Second {
			t.Errorf("%v: read back as %+v, %q", s, back, got)
		}
		for _, other := range sentinels {
			if errors.Is(got, other) != errors.Is(err, other) {
				t.Errorf("%v: rebuilt, errors.Is %v is %v, want %v", s, other, errors.Is(got, other), errors.Is(err, other))
			}
		}
	}
	if h := Hand("q1", Asked{}, time.Now()); h != nil {
		t.Errorf("an answered ask is handed on: %+v", h)
	}
	failed, _ := HandedFrom((&Handed{Cause: CauseFailed, Text: "reset"}).Encode())
	if err := failed.Err(); err.Error() != "reset" || errors.Is(err, spec.ErrEngineDown) || errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a failure of no kind: %v", err)
	}
	for _, s := range []string{"", "{", `{"id":"q1"}`} {
		if _, ok := HandedFrom(s); ok {
			t.Errorf("%q read as a handed ask", s)
		}
	}
}

// The config hash's variable the small program reads is the one config
// writes into a launch.
//
// What it costs when this fails: every ask from the small program names no
// config, and the Engine answers from another config than the session's.
func TestTheConfigVariableIsConfigs(t *testing.T) {
	t.Parallel()
	if EnvConfig != roster.ConfigEnv {
		t.Errorf("hookask reads %q, config writes %q", EnvConfig, roster.ConfigEnv)
	}
}
