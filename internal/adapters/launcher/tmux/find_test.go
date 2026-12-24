package tmux

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// tmux is here with the version it says, not here where there is none on PATH,
// and unread where it would not answer.
//
// What it costs when this fails: New fleet says a computer has no tmux, or has
// one, on a look that failed.
func TestFindSaysWhatTmuxSaid(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		out  string
		err  error
		want spec.Found
	}{
		{"tmux 3.5a\n", nil, spec.Found{Name: "tmux", Here: spec.Yes, Version: "3.5a"}},
		{"tmux v3.4.0", nil, spec.Found{Name: "tmux", Here: spec.Yes, Version: "3.4.0"}},
		{"tmux next", nil, spec.Found{Name: "tmux", Here: spec.Yes}},
		{"", fmt.Errorf("%w: not found", ErrNoTmux), spec.Found{Name: "tmux", Here: spec.No}},
		{"", errors.New("it did not answer"), spec.Found{Name: "tmux"}},
	} {
		l := &Launcher{Run: func(context.Context, []string) ([]byte, error) { return []byte(c.out), c.err }}
		if got := l.Find(t.Context()); got != c.want {
			t.Errorf("%q, %v is %+v, not %+v", c.out, c.err, got, c.want)
		}
	}
}
