package cmd

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/registry"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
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
	state := isolate.TempDir(t)
	t.Setenv("XDG_STATE_HOME", state)
	t.Setenv("LOCALAPPDATA", isolate.TempDir(t)) // where Windows has them
	t.Setenv("SKEIN_FILE", "")
	t.Setenv("SKEIN_PROJECT", "")
	t.Setenv("SKEIN_AGENT", "")
	t.Chdir(isolate.TempDir(t))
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

// SKEIN_FLEET names the fleet a command runs on, over SKEIN_PROJECT, which
// a session skein started carries, and under SKEIN_FILE.
//
// What it costs when this fails: a person who names a fleet in an agent's
// session starts or stops another fleet's agents.
func TestTheFleetIsNamedByTheEnvironment(t *testing.T) {
	state := isolate.TempDir(t)
	t.Setenv("XDG_STATE_HOME", state)
	t.Setenv("SKEIN_FILE", "")
	t.Chdir(isolate.TempDir(t))
	for _, n := range []string{"acme", "zeta"} {
		if _, err := registry.Register(envDirs(t), n, filepath.Join(state, n, "skein.toml"), time.Unix(1, 0)); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct{ fleet, project, file, want string }{
		{"zeta", "acme", "", filepath.Join(state, "zeta", "skein.toml")},
		{"", "acme", "", filepath.Join(state, "acme", "skein.toml")},
		{"ghost", "acme", "", filepath.Join(state, "acme", "skein.toml")},
		{"zeta", "", "other.toml", "other.toml"},
	} {
		t.Setenv("SKEIN_FLEET", c.fleet)
		t.Setenv("SKEIN_PROJECT", c.project)
		t.Setenv("SKEIN_FILE", c.file)
		if f, code := ResolveRoster(envDirs(t), RosterAsk{File: "skein.toml"}); f != c.want || code != 0 {
			t.Errorf("SKEIN_FLEET=%q SKEIN_PROJECT=%q SKEIN_FILE=%q gave %q, exit %d, want %q", c.fleet, c.project, c.file, f, code, c.want)
		}
	}
}

// --no-color takes the app's colour off as NO_COLOR does, and without it the
// environment stands.
//
// What it costs when this fails: a person who asked for no colour gets a
// painted screen from the one command they look at longest.
func TestNoColorReachesTheApp(t *testing.T) { //nolint:paralleltest // it sets the environment, and ui.Run is the run's
	was := ui.Run
	t.Cleanup(func() { ui.Run = was })
	for _, c := range []struct {
		flag      bool
		env, want string
	}{{true, "", "1"}, {false, "", ""}, {false, "yes", "yes"}} {
		t.Setenv("NO_COLOR", c.env)
		ui.Run.NoColour = c.flag
		if got := noColour("NO_COLOR"); got != c.want {
			t.Errorf("--no-color=%v with NO_COLOR=%q reads %q, want %q", c.flag, c.env, got, c.want)
		}
	}
}

// --no-input at a terminal with a person at it asks nothing.
//
// What it costs when this fails: a script run at a terminal waits on a
// question it was told not to ask.
func TestNoInputAsksNobody(t *testing.T) {
	t.Setenv("SKEIN_AGENT", "")
	atTerminal(t, &ask.Person{})
	was := ui.Run
	t.Cleanup(func() { ui.Run = was })
	if !CanAsk() {
		t.Fatal("the person at the terminal can't be asked")
	}
	if ui.Run.NoInput = true; CanAsk() {
		t.Error("--no-input leaves a person to be asked")
	}
}

// An agent's session has a terminal and no person at it: asking there waits
// for nobody, so it gets the missing file, and the load ends not ready with the
// runnable lines.
//
// What it costs when this fails: an agent that ran a skein command from the
// wrong folder hangs on "Which project?" until it is killed.
func TestAnAgentsSessionIsNeverAskedWhichProject(t *testing.T) {
	state := isolate.TempDir(t)
	t.Setenv("XDG_STATE_HOME", state)
	t.Setenv("LOCALAPPDATA", isolate.TempDir(t)) // where Windows has them
	t.Setenv("SKEIN_FILE", "")
	t.Setenv("SKEIN_PROJECT", "")
	t.Setenv("SKEIN_AGENT", "builder-2")
	t.Chdir(isolate.TempDir(t))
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
