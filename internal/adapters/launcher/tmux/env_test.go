package tmux

import (
	"context"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// G-093: a session tmux starts inherits the tmux server's environment, and -e
// sets a variable and cannot unset one, so a default-home agent's command
// starts through env -u. An agent with a label has the variable set by -e and
// runs as it is.
func TestHomeEnv(t *testing.T) {
	t.Parallel()
	argv := []string{"claude", "--session-id", "0f1e2d3c-4b5a-4968-8776-655443322110"}
	for name, tc := range map[string]struct {
		env  map[string]string
		want string
	}{
		"default home": {
			env:  map[string]string{"SKEIN_AGENT": "builder-2"},
			want: "tmux new-session -d -s acme_builder-2 -e SKEIN_AGENT=builder-2 -- env -u CLAUDE_CONFIG_DIR claude --session-id 0f1e2d3c-4b5a-4968-8776-655443322110",
		},
		"no environment": {
			want: "tmux new-session -d -s acme_builder-2 -- env -u CLAUDE_CONFIG_DIR claude --session-id 0f1e2d3c-4b5a-4968-8776-655443322110",
		},
		"labelled home": {
			env:  map[string]string{"SKEIN_AGENT": "builder-2", spec.ConfigDirVar: "/h/work"},
			want: "tmux new-session -d -s acme_builder-2 -e CLAUDE_CONFIG_DIR=/h/work -e SKEIN_AGENT=builder-2 -- claude --session-id 0f1e2d3c-4b5a-4968-8776-655443322110",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := &recorder{}
			if _, err := (&Launcher{Run: r.run}).Start(context.Background(), "acme", "builder-2", spec.Command{Argv: argv, Env: tc.env}); err != nil {
				t.Fatal(err)
			}
			got := started(t, r.ran)
			if len(got) == 0 || got[0] != tc.want {
				t.Errorf("ran %q\nwant  %q", strings.Join(got, "\n"), tc.want)
			}
		})
	}
}

// A command with no argv is left alone: there is nothing for env to run.
func TestHomeEnvLeavesAnEmptyCommand(t *testing.T) {
	t.Parallel()
	if got := homeArgv(nil, nil); len(got) != 0 {
		t.Errorf("homeArgv of nothing = %q", got)
	}
}
