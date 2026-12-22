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
