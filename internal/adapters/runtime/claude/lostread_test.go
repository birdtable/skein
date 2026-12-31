package claude

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/step"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A home whose read panicked is unread, named, beside the homes that were
// read, and the round's step ends with the panic.
//
// What it costs when this fails: the home reads as one with no session, and
// each agent in it is started a second time.
func TestAHomeLostToAPanicIsUnread(t *testing.T) {
	t.Parallel()
	alive := func(int, string) spec.Tri { return spec.Unread }
	run := func(_ context.Context, c Call) ([]byte, error) {
		if strings.HasSuffix(c.ConfigDir, "work") {
			panic("planted")
		}
		return []byte("[]"), nil
	}
	var l Listing
	err := step.Run(t.Context(), step.Limits{Grace: time.Minute}, func(ctx context.Context) error {
		l = List(ctx, run, alive, []Home{{Label: "default", Dir: isolate.TempDir(t)}, {Label: "work", Dir: isolate.TempDir(t) + "/work"}})
		return nil
	})
	if len(l.Unread) != 1 || !strings.HasPrefix(l.Unread[0], "work: ") {
		t.Errorf("unread: %q, want the work home alone", l.Unread)
	}
	if len(l.NoList) != 1 || !strings.HasPrefix(l.NoList[0], "work: ") {
		t.Errorf("lists not read: %q, want the work home's alone, which holds a start", l.NoList)
	}
	if _, ok := errors.AsType[*step.Panic](err); !ok {
		t.Errorf("the step ended with %v, want the panic", err)
	}
}

// A list cut off says by what: its caller's end or its own limit, and a list
// claude failed is neither. The words for a person stay beside the cause.
//
// What it costs when this fails: the record of a list the Engine's stop cut
// off says its answer could not be read, which sends a person to look at claude.
func TestAListCutOffKeepsItsCause(t *testing.T) { //nolint:paralleltest // serial: fake sets variables of the process
	fake(t)
	ended, end := context.WithCancel(t.Context())
	end()
	short := func(ctx context.Context, c Call) ([]byte, error) { return run(ctx, c, 300*time.Millisecond, MaxOutput) }
	for _, c := range []struct { //nolint:paralleltest // serial: fake, above, set variables of the process
		name, mode    string
		ctx           context.Context //nolint:containedctx // the case's own caller
		run           Runner
		canceled, out bool
	}{
		{"its caller ended", "", ended, Exec, true, false},
		{"its limit ran out", "slow", t.Context(), short, false, true},
		{"claude failed", "fail", t.Context(), Exec, false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			l := List(c.ctx, c.run, nil, []Home{{Label: "default", Dir: home(t, "", nil, c.mode)}})
			if len(l.NoList) != 1 || len(l.NoListErrs) != 1 || l.NoListErrs[0].Error() != l.NoList[0] {
				t.Fatalf("no list %q, causes %v: want one of each, in the same words", l.NoList, l.NoListErrs)
			}
			var late interface{ Timeout() bool }
			err := l.NoListErrs[0]
			if errors.Is(err, context.Canceled) != c.canceled || errors.As(err, &late) != c.out || errors.Is(err, ErrTimeout) != c.out {
				t.Errorf("the cause is %v, want canceled %v, a timeout %v", err, c.canceled, c.out)
			}
		})
	}
}
