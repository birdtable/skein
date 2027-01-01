package process_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/database/process"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// telling is an opener of one database whose file the test tells of, and
// whose close is what unclosed says. said is the program's log.
type telling struct {
	tells    chan func(error)
	unclosed error
	mu       sync.Mutex
	said     []string
}

func (o *telling) Open(context.Context, string) (io.Closer, error) { return o, nil }
func (o *telling) TellFile(tell func(error))                       { o.tells <- tell }
func (o *telling) Close() error                                    { return o.unclosed }

func (o *telling) say(format string, a ...any) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.said = append(o.said, fmt.Sprintf(format, a...))
}

func (o *telling) says(what string) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return slices.ContainsFunc(o.said, func(s string) bool { return strings.Contains(s, what) })
}

// serveTelling runs one on o with fleet-acme open, and is what tells of its
// file.
func serveTelling(t *testing.T, o *telling, idle time.Duration) (it one, tell func(error)) {
	t.Helper()
	o.tells = make(chan func(error), 1)
	it = serve(t, process.Config{Databases: o, Waiting: func() (int, error) { return 0, nil }, Rest: hang, IdleClose: idle, Say: o.say})
	if err := it.Open(t.Context(), "fleet-acme"); err != nil {
		t.Fatal(err)
	}
	return it, <-o.tells
}

// A database whose file did not open again is named broken, with why, by the
// health and the log, until it is open again.
//
// What it costs when this fails: a fleet whose database answers nothing looks
// well in skein doctor.
func TestADatabaseWhoseFileIsNotOpenIsNamedUntilItIs(t *testing.T) {
	t.Parallel()
	it, tell := serveTelling(t, &telling{}, 0)
	o := it.config.Databases.(*telling) //nolint:forcetypeassert // given above
	why := fmt.Errorf("%w: the disk does not answer", spec.ErrNotReopened)
	tell(why)
	want := []spec.BrokenDatabase{{Name: "fleet-acme", Reason: why.Error()}}
	if h, err := it.Health(t.Context()); err != nil || !slices.Equal(h.Broken, want) {
		t.Errorf("its health names %v, %v, want %v", h.Broken, err, want)
	}
	if !o.says("fleet-acme: " + why.Error()) {
		t.Errorf("its log is %q, want the reason", o.said)
	}
	if err := it.Open(t.Context(), "fleet-acme"); err != nil {
		t.Errorf("a request for it is refused, which would try nothing: %v", err)
	}
	tell(nil)
	if h, err := it.Health(t.Context()); err != nil || len(h.Broken) != 0 {
		t.Errorf("once open again its health names %v, %v", h.Broken, err)
	}
	if !o.says("open again") {
		t.Errorf("its log is %q, want that it is open again", o.said)
	}
}

// A database whose close never returned ends skein-database with the reason,
// whether a swap or its own idle close met it, and the lock is held until the
// process is gone.
//
// What it costs when this fails: the fleet's database answers nothing until a
// person restarts skein, or the next skein-database opens a file this one
// still holds.
func TestACloseThatNeverReturnedEndsIt(t *testing.T) {
	t.Parallel()
	unclosed := fmt.Errorf("%w after 31s", spec.ErrNotClosed)
	for what, c := range map[string]struct {
		idle time.Duration
		tell bool
	}{
		"a swap's": {tell: true},
		"idle's":   {idle: 50 * time.Millisecond},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			it, tell := serveTelling(t, &telling{unclosed: unclosed}, c.idle)
			if c.tell {
				tell(unclosed)
			}
			select {
			case err := <-it.ended:
				if !errors.Is(err, spec.ErrNotClosed) || !strings.Contains(err.Error(), "so that another can open fleet-acme's database") {
					t.Errorf("it ended on %v, want why", err)
				}
			case <-time.After(hang):
				t.Fatal("it did not end")
			}
			if err := process.Run(t.Context(), process.Config{State: it.config.State, Sockets: it.config.Sockets, Start: "later"}); !errors.Is(err, process.ErrRunning) {
				t.Errorf("another beside it, its process still there: %v, want %v", err, process.ErrRunning)
			}
		})
	}
}
