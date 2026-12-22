package claudebg

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// order records what happened, in the order it happened.
type order struct{ events []string }

type fakeTruster struct {
	o   *order
	err error
}

func (f fakeTruster) Trust(_ context.Context, home, dir string) (string, error) {
	f.o.events = append(f.o.events, "trust "+home+" "+dir)
	return dir, f.err
}

// A background start gives its folder trust before anything runs, and a
// trust the runtime refuses stops the start with its reason, with no Runner
// call, even for a command line that would not build: the trust is the first
// step, not an afterthought of the argv.
//
// What it costs when this fails: a background session starts at a trust
// prompt nobody can see, and sits there as busy.
func TestTrustFirst(t *testing.T) {
	t.Parallel()
	c := builder("/work/acme/builder-2")
	t.Run("trust, then the run", func(t *testing.T) {
		t.Parallel()
		o := &order{}
		l := &Launcher{Trust: fakeTruster{o: o}, Home: "default", Records: "/state", Run: func(_ context.Context, argv []string) ([]byte, error) {
			o.events = append(o.events, "run "+strings.Join(argv[:3], " "))
			return nil, errors.New("the Runner ran, which is all this asks")
		}}
		_, _ = l.Start(t.Context(), "acme", "builder-2", c)
		if want := []string{"trust default /work/acme/builder-2", "run env -C /work/acme/builder-2"}; !slices.Equal(o.events, want) {
			t.Errorf("events %q, want %q", o.events, want)
		}
	})
	t.Run("a refused write stops the start", func(t *testing.T) {
		t.Parallel()
		o := &order{}
		why := errors.New("the file is read-only")
		l := &Launcher{Trust: fakeTruster{o: o, err: why}, Home: "default", Records: "/state", Run: func(context.Context, []string) ([]byte, error) {
			o.events = append(o.events, "run")
			return nil, nil
		}}
		bad := c
		bad.Argv = []string{"not-claude"}
		for _, cmd := range []spec.Command{c, bad} {
			if _, err := l.Start(t.Context(), "acme", "builder-2", cmd); !errors.Is(err, why) {
				t.Errorf("Start: %v, want the trust's reason", err)
			}
		}
		if slices.Contains(o.events, "run") {
			t.Errorf("a refused trust still ran: %q", o.events)
		}
	})
	t.Run("no truster, nothing to give", func(t *testing.T) {
		t.Parallel()
		if err := (&Launcher{}).trustFirst(t.Context(), c); err != nil {
			t.Errorf("trustFirst: %v", err)
		}
	})
}
