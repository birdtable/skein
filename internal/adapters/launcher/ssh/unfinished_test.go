package ssh

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A session on the host whose label failed is closed though the start's
// context ended meanwhile, and one that could not be closed, as where ssh
// itself failed, is handed back beside the error. One tmux says is gone is
// not.
//
// What it costs when this fails: a session runs on another machine that no
// List finds and that skein never says it started.
func TestASessionThatCouldNotBeClosedIsHandedBack(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		kill error
		key  string
	}{
		"closed":           {nil, ""},
		"gone by itself":   {&ExitError{Status: 1}, ""},
		"ssh itself fails": {&ExitError{Status: 255}, "acme_hub"},
		"no answer":        {errors.New("did not answer"), "acme_hub"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			killed := false
			run := func(ctx context.Context, argv []string) ([]byte, error) {
				line := strings.Join(argv, " ")
				switch {
				case strings.Contains(line, "@skein-agent"):
					cancel()
					return nil, ctx.Err()
				case strings.Contains(line, "kill-session"):
					killed = ctx.Err() == nil
					return nil, c.kill
				}
				return nil, nil
			}
			h, err := (&Launcher{Host: "box", Run: run}).Start(ctx, "acme", "hub", spec.Command{Argv: []string{"claude"}})
			if !errors.Is(err, context.Canceled) || c.key != "" && !strings.Contains(err.Error(), "closing the session it left") {
				t.Errorf("the start ended %v, want the label's error and the close's", err)
			}
			if !killed || h.Key != c.key {
				t.Errorf("closed under a live context %v, and handed back %q; want true and %q", killed, h.Key, c.key)
			}
		})
	}
}
