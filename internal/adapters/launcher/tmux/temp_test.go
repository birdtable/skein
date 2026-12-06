package tmux

import (
	"context"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/adapters/runtime/claude"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// #3481: the agent's own temp folder reaches this launcher's child under
// every name a program reads it by.
//
// What it costs when this fails: a program that reads TMP or TEMP writes to
// the machine's shared temp folder, which nobody counts or prunes.
func TestAnAgentsTempFolderReachesTheLaunch(t *testing.T) {
	t.Parallel()
	c, err := (&claude.Claude{}).Start(spec.StartSpec{Project: "acme", Agent: "hub", SessionID: "00000000-0000-4000-8000-000000000001", Tmp: "/s/hub/tmp"})
	if err != nil {
		t.Fatal(err)
	}
	r := &recorder{}
	if _, err := (&Launcher{Run: r.run}).Start(context.Background(), "acme", "hub", c); err != nil {
		t.Fatal(err)
	}
	got := strings.Join(r.ran, "\n")
	for _, want := range []string{"TMPDIR=/s/hub/tmp", "TMP=/s/hub/tmp", "TEMP=/s/hub/tmp"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %s in:\n%s", want, got)
		}
	}
}
