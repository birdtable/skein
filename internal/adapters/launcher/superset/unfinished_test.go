package superset

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A terminal Superset made and whose id was not read is handed back by its
// workspace beside the error, since it runs.
//
// What it costs when this fails: an agent runs that skein never says it
// started, and a later round starts it again.
func TestATerminalWhoseIDWasNotReadIsHandedBack(t *testing.T) {
	t.Parallel()
	r := &recorder{answer: map[string]func() ([]byte, error){
		"superset workspaces list": func() ([]byte, error) {
			return []byte(`[{"id":"w9","name":"acme-hub","type":"local","tags":"skein:acme"}]`), nil
		},
		"superset terminals create": func() ([]byte, error) { return []byte("made it"), nil },
	}}
	s := &Launcher{Run: r.run, Project: "0f1e2d3c-4b5a-4968-8776-655443322110", Records: isolate.TempDir(t)}
	if err := s.writeRecord("acme", "hub", supersetRecord{Workspace: "w9"}); err != nil {
		t.Fatal(err)
	}
	h, err := s.Start(t.Context(), "acme", "hub", cmd)
	if err == nil || !strings.Contains(err.Error(), "reading the terminal superset made for hub") {
		t.Errorf("the start ended %v, want the terminal's id unread", err)
	}
	if h.Key != "w9" || h.Agent != "hub" {
		t.Errorf("it handed back %+v, want hub's in w9", h)
	}
}
