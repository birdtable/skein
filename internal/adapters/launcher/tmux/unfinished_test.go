package tmux

import (
	"context"
	"errors"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A session whose label failed is closed though the start's context ended
// meanwhile, and one that could not be closed is handed back beside the
// error. One tmux says is gone is not.
//
// What it costs when this fails: a session runs that no List finds and that
// skein never says it started.
func TestASessionThatCouldNotBeClosedIsHandedBack(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		kill error
		key  string
	}{
		"closed":         {nil, ""},
		"gone by itself": {&ExitError{Status: 1}, ""},
		"not closed":     {errors.New("did not answer in 10s"), "acme_hub"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			r, killed := &recorder{}, false
			run := func(ctx context.Context, argv []string) ([]byte, error) {
				switch {
				case argv[1] == "set-option" && argv[4] == "@skein-agent":
					cancel()
					return nil, ctx.Err()
				case argv[1] == "kill-session" && argv[3] == exact("acme_hub"):
					killed = ctx.Err() == nil
					return nil, c.kill
				}
				return r.run(ctx, argv)
			}
			h, err := (&Launcher{Run: run}).Start(ctx, "acme", "hub", spec.Command{Argv: []string{"claude"}})
			if !errors.Is(err, context.Canceled) || c.key != "" && !errors.Is(err, c.kill) {
				t.Errorf("the start ended %v, want the label's error and the close's", err)
			}
			if !killed || h.Key != c.key {
				t.Errorf("closed under a live context %v, and handed back %q; want true and %q", killed, h.Key, c.key)
			}
		})
	}
}
