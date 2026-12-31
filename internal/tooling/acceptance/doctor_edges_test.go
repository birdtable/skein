package acceptance

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/tooling/clitest"
)

// Through the binary: after a start,
// doctor --edges lists every adapter the binary links. tmux, the roster's
// launcher, is linked and named with the calls the start made; Superset,
// linked and never called, is a row with no calls, not named by the
// roster; and the human form greys it as the JSON says.
//
// What it costs when this fails: an adapter skein links and never called is
// not seen, so the outside call that did not happen is the one doctor
// cannot show.
func TestDoctorEdgesListsEveryLinkedAdapterWithItsCalls(t *testing.T) {
	t.Parallel()
	_, env, run := fleetMachine(t)
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	pushed(t, filepath.Join(env[clitest.VarData], "skein", "tidy", "agents", "builder-1"))
	if r := run("fleet", "init"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("agent", "start", "builder-1"); r.Code != 0 || !strings.Contains(r.Out(), "started 1") {
		t.Fatalf("start: exit %d:\n%s", r.Code, r.Out())
	}
	// the start's calls reach the record as the Engine takes them in, a moment
	// after the start returns: read until tmux shows them
	var report struct {
		Edges []struct {
			Adapter       string
			Linked, Named bool
			Calls         int
		}
		Unread []string
	}
	rows := map[string]int{}
	deadline := time.After(30 * time.Second)
	for read := true; read; {
		r := run("doctor", "--edges", "--json")
		report.Edges, report.Unread = nil, nil
		if err := json.Unmarshal([]byte(r.Stdout), &report); err != nil || r.Code != 0 {
			t.Fatalf("doctor --edges --json: exit %d, %v:\n%s", r.Code, err, r.Out())
		}
		rows = map[string]int{}
		for i, e := range report.Edges {
			rows[e.Adapter] = i
		}
		if i, ok := rows["launcher/tmux"]; ok && report.Edges[i].Calls > 0 {
			break
		}
		select {
		case <-deadline:
			read = false
		case <-time.After(200 * time.Millisecond):
		}
	}
	tmux, ok := rows["launcher/tmux"]
	if !ok || !report.Edges[tmux].Linked || !report.Edges[tmux].Named || report.Edges[tmux].Calls == 0 {
		t.Errorf("tmux, the launcher the start used: %+v in %+v", report.Edges[tmux], report.Edges)
	}
	superset, ok := rows["launcher/superset"]
	if !ok || !report.Edges[superset].Linked || report.Edges[superset].Named || report.Edges[superset].Calls != 0 {
		t.Errorf("Superset, linked and never called, is not a row of no calls: %+v", report.Edges)
	}
	if len(report.Unread) != 0 {
		t.Errorf("the record was not read: %v", report.Unread)
	}
	human := run("doctor", "--edges")
	if human.Code != 0 || !strings.Contains(human.Out(), "launcher/superset") || !strings.Contains(human.Out(), "0 calls; not named by the roster") {
		t.Errorf("doctor --edges: exit %d:\n%s", human.Code, human.Out())
	}
}
