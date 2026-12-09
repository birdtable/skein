package engine

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// downList is an Engine's list that answers err to every read.
type downList struct {
	spec.FleetList
	err error
}

func (d downList) Read(context.Context) ([]spec.Fleet, error) { return nil, d.err }

// A hand-over reads the list only once the Engine is there, and a dry run
// reads a down Engine as listing nothing, so it says what it would hand over.
//
// What it costs when this fails: up --apply --watch hands a fleet to an
// Engine that never answered, or a dry run fails where it should plan.
func TestAHandOverReadsTheListOnceTheEngineIsThere(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := spec.Fleet{Name: "acme", File: "/acme/skein.toml"}
	notThere := errors.New("the Engine did not answer")
	if _, err := ListedOnceReady(ctx, downList{err: spec.ErrEngineDown}, f, false, func() error { return notThere }); !errors.Is(err, notThere) {
		t.Errorf("not ready: %v, want the readiness's own error", err)
	}
	listed, err := ListedOnceReady(ctx, downList{err: spec.ErrEngineDown}, f, true, func() error { return nil })
	if err != nil || listed {
		t.Errorf("a dry run of a down Engine: listed %v, %v; want not listed, no error", listed, err)
	}
	if _, err := ListedOnceReady(ctx, downList{err: spec.ErrEngineDown}, f, false, func() error { return nil }); !errors.Is(err, spec.ErrEngineDown) {
		t.Errorf("an applied hand-over to a down Engine: %v, want ErrEngineDown", err)
	}
	if got := DownRefusal(spec.ErrEngineDown); !strings.Contains(got, "nothing taken off") || !strings.Contains(got, "skein engine start --apply, then skein down again") {
		t.Errorf("down's refusal for a down Engine is %q, want it to say nothing is taken off", got)
	}
	if got := DownRefusal(errors.New("boom")); !strings.Contains(got, "could not read the Engine's list: boom") {
		t.Errorf("down's refusal for an unread list is %q", got)
	}
}
