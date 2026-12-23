package read_test

import (
	"testing"

	"github.com/birdtable/skein/internal/tooling/readtest"
	"github.com/birdtable/skein/internal/view/read"
)

// Home counts the declared agents whose state was not read apart from the
// rest: of acme's, builder-2 alone.
//
// What it costs when this fails: a project with one agent read says nothing
// runs and nothing needs you, over the rest nobody read (R5).
func TestHomeCountsTheAgentsItDidNotRead(t *testing.T) { //nolint:paralleltest // serial: Config sets the state folder in the environment
	h, err := read.New(readtest.Config(t)).Home(bg)
	if err != nil {
		t.Fatal(err)
	}
	if p := h.Projects[0]; p.Name != "acme" || p.Unread == nil || *p.Unread != 1 || p.Working == nil {
		t.Errorf("%s counts %v agents unread, want acme's 1, builder-2, with the rest read", p.Name, p.Unread)
	}
}
