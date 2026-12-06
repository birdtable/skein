package superset

import (
	"context"
	"errors"
	"testing"

	"github.com/birdtable/go-console/shell"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// #3522: a session's argv with a newline in it, a second command once it is
// a shell line, is refused before Superset is asked anything: no workspace,
// no terminal, nothing run. The refusal is the one quoter's.
//
// What it costs when this fails: the line after the newline runs in the
// agent's terminal, with skein's environment.
func TestAnArgvWithANewlineIsRefusedAndNothingRuns(t *testing.T) {
	t.Parallel()
	r := &recorder{}
	s := &Launcher{Run: r.run, Records: t.TempDir(), Env: func(string) string { return "" }}
	c := spec.Command{Argv: []string{"claude", "--", "Pick up your ticket.\nrm -rf ~"}, Dir: "/w/builder-2"}
	if _, err := s.Start(context.Background(), "acme", "builder-2", c); !errors.Is(err, shell.ErrNewline) {
		t.Fatalf("start: %v, want the quoter's newline refusal", err)
	}
	if len(r.ran) != 0 {
		t.Errorf("ran %q", r.ran)
	}
}
