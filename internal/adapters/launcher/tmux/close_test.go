package tmux

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// R3: CloseDead closes a pane whose process is dead and nothing else. A
// live pane, and one tmux could not be asked about, are refused and no
// kill-session is sent.
func TestCloseDeadLeavesALivePane(t *testing.T) {
	ctx := context.Background()
	h := spec.NewHandle("tmux", "hub", "acme_hub", nil)
	killed := func(r *recorder) bool {
		for _, c := range r.ran {
			if strings.Contains(c, "kill-session") {
				return true
			}
		}
		return false
	}
	for _, c := range []struct {
		name string
		out  string
		err  error
		dead bool
	}{
		{"live", "0 \n", nil, false},
		{"unread", "", errors.New("tmux: command not found"), false},
		{"dead", "1 137\n", nil, true},
	} {
		r := &recorder{out: []byte(c.out), err: c.err}
		err := (&Launcher{Run: r.run}).CloseDead(ctx, h)
		if c.dead != (err == nil) || c.dead != killed(r) {
			t.Errorf("%s: err %v, killed %v, want dead %v: %v", c.name, err, killed(r), c.dead, r.ran)
		}
		if !c.dead && !errors.Is(err, spec.ErrNotDead) {
			t.Errorf("%s: %v is not ErrNotDead", c.name, err)
		}
	}
}
