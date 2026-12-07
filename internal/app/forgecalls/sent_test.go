package forgecalls_test

import (
	"context"
	"testing"

	"github.com/birdtable/skein/internal/app/forgecalls"
	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

type eventsTaken []spec.SpoolEvent

func (s *eventsTaken) PutEvent(_ context.Context, e spec.SpoolEvent, _ []byte) error {
	*s = append(*s, e)
	return nil
}

// A counted call's line is given to the engine too, where one is wired.
//
// What it costs when this fails: the database lacks the forge calls.
func TestACountedCallIsSentToTheEngine(t *testing.T) {
	t.Parallel()
	var sent eventsTaken
	d := forgecalls.Deps{CLI: &fakeCLI{}, Dirs: paths.Dirs{State: isolate.TempDir(t)}, Events: &sent}
	if _, err := forgecalls.Run(context.Background(), d, forgecalls.Caller{Project: "acme", Agent: "builder-2"}, []string{"pr", "view", "1"}); err != nil {
		t.Fatal(err)
	}
	if len(sent) != 1 || sent[0].Kind != spool.ForgeCall || sent[0].ID == "" || sent[0].Project != "acme" {
		t.Errorf("sent %+v, want the call's line", sent)
	}
}
