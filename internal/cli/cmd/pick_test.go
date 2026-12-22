package cmd

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/registry"
	"github.com/birdtable/skein/internal/tooling/ask"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// With several projects registered, none named and no skein.toml here, a
// command that reaches for the roster asks which on a terminal, and one that
// does not ask keeps the missing file the load then explains.
//
// What it costs when this fails: a picker nobody can answer hangs a script,
// or a person is sent to retype a project name the machine already knows.
func TestTheRosterIsPickedFromSeveralProjectsOnlyWhenAsked(t *testing.T) {
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	t.Setenv("LOCALAPPDATA", isolate.TempDir(t)) // where Windows has them
	t.Setenv("SKEIN_FILE", "")
	t.Setenv("SKEIN_PROJECT", "")
	t.Setenv("SKEIN_AGENT", "")
	t.Chdir(t.TempDir())
	for _, n := range []string{"acme", "zeta"} {
		if _, err := registry.Register(envDirs(t), n, filepath.Join(state, n, "skein.toml"), time.Unix(1, 0)); err != nil {
			t.Fatal(err)
		}
	}
	want := filepath.Join(state, "zeta", "skein.toml")
	p := &ask.Person{Yes: func(string) bool { return true }, Reply: func(string) (string, bool) { return "zeta", true }}
	atTerminal(t, p) // a person at the terminal

	ask := RosterAsk{File: "skein.toml"}
	if f, _ := ResolveRoster(envDirs(t), ask); f != "skein.toml" || len(p.Asked()) != 0 {
		t.Errorf("a command that never reaches for the roster got %q after %v", f, p.Asked())
	}
	ask.Pick = true
	if f, _ := ResolveRoster(envDirs(t), ask); f != want || len(p.Asked()) != 1 {
		t.Errorf("picked %q after %v, want %q after one question", f, p.Asked(), want)
	}
	// Backing out of the pick returns what nobody to ask returns, ("", false),
	// to the same branch of the caller; a pick asked as lines can't be backed
	// out of, so the session with nobody at it stands in for it.
	useConsole(t, NewConsole())
	if f, _ := ResolveRoster(envDirs(t), ask); f != "skein.toml" {
		t.Errorf("backing out gave %q, want the missing file", f)
	}
}

// An agent's session has a terminal and no person at it: asking there waits
// for nobody, so it gets the missing file, and the load ends not ready with the
// runnable lines.
//
// What it costs when this fails: an agent that ran a skein command from the
// wrong folder hangs on "Which project?" until it is killed.
func TestAnAgentsSessionIsNeverAskedWhichProject(t *testing.T) {
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	t.Setenv("LOCALAPPDATA", isolate.TempDir(t)) // where Windows has them
	t.Setenv("SKEIN_FILE", "")
	t.Setenv("SKEIN_PROJECT", "")
	t.Setenv("SKEIN_AGENT", "builder-2")
	t.Chdir(t.TempDir())
	for _, n := range []string{"acme", "zeta"} {
		if _, err := registry.Register(envDirs(t), n, filepath.Join(state, n, "skein.toml"), time.Unix(1, 0)); err != nil {
			t.Fatal(err)
		}
	}
	p := &ask.Person{Reply: func(string) (string, bool) { return "zeta", true }}
	atTerminal(t, p)
	if f, _ := ResolveRoster(envDirs(t), RosterAsk{File: "skein.toml", Pick: true}); f != "skein.toml" || len(p.Asked()) != 0 {
		t.Errorf("an agent's session got %q after %v, want the missing skein.toml the load explains", f, p.Asked())
	}
}
