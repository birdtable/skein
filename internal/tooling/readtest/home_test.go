package readtest

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	formation "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// TestTheFixturesSessionsRunWhereItsRosterPutsItsAgents holds the made-up
// machine together on every system: acme's home is absolute, and each
// agent with a session has its record's folder and its transcripts' folder
// where the roster puts its worktree.
//
// What it costs when this fails: no session matches an agent, so every
// test of the view reads a fleet of agents that never started.
func TestTheFixturesSessionsRunWhereItsRosterPutsItsAgents(t *testing.T) { //nolint:paralleltest // serial: Config sets the state folder in the environment
	cfg := Config(t)
	if !filepath.IsAbs(Home()) {
		t.Fatalf("acme's home is %s, which is not absolute here", Home())
	}
	ps, err := Projects()
	if err != nil {
		t.Fatal(err)
	}
	var acme *formation.Formation
	for _, p := range ps {
		if p.Name == project {
			acme = p.Formation
		}
	}
	if acme == nil {
		t.Fatal("the fixtures hold no acme")
	}
	for pid, name := range map[string]string{"4101": "hub", "4202": "shop-lead"} {
		a, ok := acme.Agent(name)
		if !ok {
			t.Fatalf("acme declares no %s", name)
		}
		if got, err := acme.AgentDir(paths.Dirs{}, a); err != nil || got != Folder(name) {
			t.Errorf("the roster puts %s in %s (%v), and the fixture says %s", name, got, err, Folder(name))
		}
		b, err := os.ReadFile(filepath.Join(cfg.ClaudeDir, "sessions", pid+".json"))
		if err != nil {
			t.Fatal(err)
		}
		var record struct {
			Cwd string `json:"cwd"`
		}
		if err := json.Unmarshal(b, &record); err != nil {
			t.Fatalf("%s's record is not JSON: %v", name, err)
		}
		if record.Cwd != Folder(name) {
			t.Errorf("%s's session runs in %s, want its worktree %s", name, record.Cwd, Folder(name))
		}
		Exists(t, Transcripts(cfg.ClaudeDir, name))
	}
}
