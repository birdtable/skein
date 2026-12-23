package cmd

// The README's pictures: what each command prints at a terminal on the
// made-up project acme, init with the banner first. `make screens` draws
// them again.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-console/ui"

	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
	"github.com/birdtable/skein/internal/tooling/screens"
)

// painted is what run prints at a terminal screens.Width cells wide, the
// banner first where the command is a hello (the root draws it for init and
// setup, not for status).
func painted(t *testing.T, hello bool, run func() int) string {
	t.Helper()
	useConsole(t, NewConsole(ui.On(ui.Terminal{Colour: true, ErrColour: true, ColourBits: 24, Width: screens.Width, Unicode: true})))
	out, _ := capture(t, func() int {
		if hello {
			con.Arrive(Brand(), "dev")
		}
		return run()
	})
	return out
}

// acme is the README's machine: the hub busy, the shop's lead idle, a
// builder Claude's list does not name, and a session skein did not start,
// in the project's main clone, so it is here, though not the project's.
// The list names each session, and the records give it procStart.
func acme(t *testing.T) string {
	t.Helper()
	t.Setenv("FAKE_CLAUDE_MODE", "")
	home := t.TempDir()
	data := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", home)
	t.Setenv("XDG_DATA_HOME", data)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("LOCALAPPDATA", isolate.TempDir(t)) // where Windows has them
	agents := filepath.Join(envDirs(t).Data, "acme", "agents")
	clone := filepath.Join(envDirs(t).Data, "acme", "repos", "me", "acme")
	sessions := filepath.Join(home, "sessions")
	if err := os.MkdirAll(sessions, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"101.json": `{"pid":101,"cwd":` + js(filepath.Join(agents, "hub")) + `,"sessionId":"s-hub","status":"busy","procStart":"a"}`,
		"102.json": `{"pid":102,"cwd":` + js(filepath.Join(agents, "shop-lead")) + `,"sessionId":"s-lead","status":"idle","procStart":"b"}`,
		"103.json": `{"pid":103,"cwd":` + js(clone) + `,"status":"waiting","procStart":"c"}`,
	} {
		if err := os.WriteFile(filepath.Join(sessions, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	list := `[{"pid":101,"cwd":` + js(filepath.Join(agents, "hub")) + `,"sessionId":"s-hub","kind":"interactive","status":"busy"},` +
		`{"pid":102,"cwd":` + js(filepath.Join(agents, "shop-lead")) + `,"sessionId":"s-lead","kind":"interactive","status":"idle"},` +
		`{"pid":103,"cwd":` + js(clone) + `,"kind":"interactive","status":"waiting"}]`
	if err := os.WriteFile(filepath.Join(home, "fake-agents.json"), []byte(list), 0o600); err != nil {
		t.Fatal(err)
	}
	swap(t, &proc.StartOf, func(pid int) (string, error) {
		return map[int]string{101: "a", 102: "b", 103: "c"}[pid], nil
	})
	return "../../app/rostertree/testdata/acme.toml"
}

// Every picture the README shows is what the command prints now.
//
// What it costs when this fails: the README shows output skein no longer
// prints, and a stranger reads the tool from a picture of an older one.
func TestTheREADMEsScreensAreWhatTheCommandsPrint(t *testing.T) {
	var fresh [2]string // the data folder and the code folder of init's machine
	cases := []struct {
		name, title string
		hello       bool
		run         func(t *testing.T) func() int
	}{
		{"status", "skein agent", false, func(t *testing.T) func() int {
			t.Helper()
			file := acme(t)
			swap(t, &EngineReads, func(string) spec.EngineReads { return engineReads{} })
			// the README's fleet is kept by the Engine and its notices reach its
			// operator, so status has nothing to warn of
			t.Setenv("XDG_CONFIG_HOME", isolate.TempDir(t))
			machineToml(t, "[notify]\nntfy = \"https://box.example.com/acme\"\n")
			if _, err := Engine.List(envDirs(t).State).Hand(t.Context(), spec.Fleet{Name: "acme", File: realOf(t, file)}); err != nil {
				t.Fatal(err)
			}
			return func() int { return Status(envDirs(t), StatusOptions{File: file, Tree: true}) }
		}},
		{"init", "skein fleet init", true, func(t *testing.T) func() int {
			t.Helper()
			dryRun(t, true)
			// a systemd machine's, so every system draws one picture
			swap(t, &systemdHere, true)
			swap(t, &loginServiceHere, true)
			// and a release's, with skein-engine beside skein, so the fleet is registered
			swap(t, &Runnable, func(string) bool { return true })
			fresh = [2]string{freshMachine(t), isolate.TempDir(t)}
			dir := filepath.Join(fresh[1], "tidy")
			o := InitOptions{Dir: dir, Pin: "0.1", Now: time.Date(2026, 10, 21, 9, 0, 0, 0, time.UTC)}
			return func() int { return Init(t.Context(), o) }
		}},
	}
	for _, s := range cases {
		fresh = [2]string{}
		t.Run(s.name, func(t *testing.T) {
			out := painted(t, s.hello, s.run(t))
			if !strings.Contains(out, "\x1b[") {
				t.Fatalf("%s printed no colour:\n%s", s.title, out)
			}
			// init names the run log it would write as this system writes a path
			runs := filepath.Join("docs", "runs") + string(filepath.Separator)
			out = strings.ReplaceAll(out, runs, "docs/runs/")
			for i, home := range []string{"~/.local/share/skein", "~/code"} { // init's own folders, as a person's machine has them
				if fresh[i] != "" {
					out = strings.ReplaceAll(strings.ReplaceAll(out, `\`, "/"), filepath.ToSlash(fresh[i]), home)
				}
			}
			screens.Keep(t, s.name, s.title, out)
		})
	}
}
