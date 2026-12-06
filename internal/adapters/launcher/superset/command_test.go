package superset

import (
	"context"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// G-016: a start gives Superset the whole session as the --command of the
// terminal it creates, and that line holds the runtime's settings flag, its
// plugin dir and every SKEIN_ variable of the command, with the
// environment's skein folders. The preset passes none of these, so a start
// that fell back to it would leave the agent with no hooks and no binding.
//
// What it costs when this fails: a Superset agent starts without its hooks
// or its binding, and skein reads it as a session it never started.
func TestCommandForm(t *testing.T) { //nolint:paralleltest // serial: fakeSuperset sets SKEIN_SUPERSET in the environment
	dir := fakeSuperset(t)
	s := inSessions(t)
	c := spec.Command{
		Argv: []string{"claude", "--settings", "/s/builder-2/settings.json", "--plugin-dir", "/p/skein", "--", "Pick up your next ticket."},
		Dir:  "/h/agents/builder-2",
		Env:  map[string]string{"SKEIN_PROJECT": "acme", "SKEIN_AGENT": "builder-2", "SKEIN_RUN": "01JDQ8Z4XKV3MW0000000000AA"},
	}
	if _, err := s.Start(context.Background(), "acme", "builder-2", c); err != nil {
		t.Fatal(err)
	}
	var created string
	for l := range strings.SplitSeq(calledSuperset(t, dir), "\n") {
		if strings.Contains(l, "terminals create") {
			created = l
		}
	}
	if !strings.Contains(created, "--command ") {
		t.Fatalf("no terminal was created with a --command:\n%s", calledSuperset(t, dir))
	}
	for _, want := range []string{"--settings /s/builder-2/settings.json", "--plugin-dir /p/skein", "SKEIN_PROJECT=acme", "SKEIN_AGENT=builder-2", "SKEIN_RUN=01JDQ8Z4XKV3MW0000000000AA", "exec env"} {
		if !strings.Contains(created, want) {
			t.Errorf("the terminal's command lacks %q:\n%s", want, created)
		}
	}
}
