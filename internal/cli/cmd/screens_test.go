package cmd

// The README's pictures: what each command prints at a terminal on the
// made-up project acme, init with the banner first. `task screens` draws
// them again. The app's are in app_screens_test.go.

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-console/ui"

	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/adapters/runtime/claude/transcript"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/tooling/isolate"
	"github.com/birdtable/skein/internal/tooling/screens"
)

// painted is what run prints at a terminal screens.Width cells wide, the
// banner first where the command is a hello (the root draws it for init and
// setup, not for status).
func painted(t *testing.T, hello bool, run func() int) string {
	t.Helper()
	useConsole(t, NewConsole(ui.On(ui.Terminal{Colour: true, ErrColour: true, ColourBits: 24, Width: screens.Width, Unicode: true})))
	out, code := capture(t, func() int {
		if hello {
			con.Arrive(Brand(), "dev")
		}
		return run()
	})
	if code != 0 {
		t.Fatalf("exit %d, so this is no picture of it:\n%s", code, out)
	}
	return out
}

// atWork is the README's agents past the three acme.toml has.
const atWork = `
[[agent]]
name       = "builder-3"
role       = "builder"
team       = "shop"
reports_to = "shop-lead"
repo       = "acme/shop"
worktree   = "builder-3"

[[agent]]
name       = "reviewer"
role       = "reviewer"
team       = "shop"
reports_to = "shop-lead"
repo       = "acme/shop"
worktree   = "reviewer"
`

// acme is the README's machine: a fleet at work, each agent's context read from
// its transcript and one builder waiting on a person, and a session skein did
// not start, in the project's main clone, so it is here, though not the
// project's. The list names each session, and the records give it procStart.
func acme(t *testing.T) string {
	t.Helper()
	t.Setenv("FAKE_CLAUDE_MODE", "")
	home := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", home)
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("LOCALAPPDATA", isolate.TempDir(t)) // where Windows has them
	write := func(path, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	fleet := filepath.Join(envDirs(t).Data, "acme")
	var list []string
	for i, a := range []struct {
		name, state string // state is the list's, as claude writes it
		context     int
	}{
		{"hub", `"status":"busy"`, 182_400},
		{"shop-lead", `"status":"idle"`, 96_100},
		{"builder-2", `"status":"busy"`, 121_700},
		{"builder-3", `"status":"waiting","waitingFor":"permission prompt"`, 58_300},
		{"reviewer", `"status":"idle"`, 24_900},
		{"", `"status":"waiting"`, 0}, // the session skein did not start
	} {
		dir, session := filepath.Join(fleet, "repos", "me", "acme"), ""
		if a.name != "" {
			id := "11111111-1111-4111-8111-11111111111" + strconv.Itoa(i)
			dir, session = filepath.Join(fleet, "agents", a.name), `"sessionId":"`+id+`",`
			write(transcript.Path(home, dir, id), `{"sessionId":"`+id+`","type":"assistant","timestamp":"2026-10-21T08:00:00Z","message":{"id":"m1","role":"assistant","model":"claude-opus-5-5","content":[{"type":"text","text":"ok"}],"usage":{"input_tokens":`+strconv.Itoa(a.context)+`,"output_tokens":5}}}`+"\n")
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		one := `{"pid":` + strconv.Itoa(101+i) + `,"cwd":` + js(dir) + `,` + session + `"kind":"interactive",` + a.state
		write(filepath.Join(home, "sessions", strconv.Itoa(101+i)+".json"), one+`,"procStart":"x"}`)
		list = append(list, one+"}")
	}
	write(filepath.Join(home, "fake-agents.json"), "["+strings.Join(list, ",")+"]")
	swap(t, &proc.StartOf, func(int) (string, error) { return "x", nil })
	const testdata = "../../app/rostertree/testdata"
	roster, err := os.ReadFile(filepath.Join(testdata, "acme.toml"))
	if err != nil {
		t.Fatal(err)
	}
	dir := isolate.TempDir(t)
	for _, beside := range []string{"agents", "kinds"} { // each agent's context limit is in its own file
		if err := os.CopyFS(filepath.Join(dir, beside), os.DirFS(filepath.Join(testdata, beside))); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"builder-3", "reviewer"} { // atWork's
		write(filepath.Join(dir, "agents", name+".toml"), "context = 200_000\n")
	}
	file := filepath.Join(dir, "skein.toml")
	write(file, string(roster)+atWork)
	return file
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
			swap(t, &loginServiceHere, true)
			// the floor's file is where a Linux has it, so every system draws one
			// picture: macOS's path has a space, and wraps on it
			here := rosterPolicy
			swap(t, &rosterPolicy, func(tree *roster.Tree, writes bool) *plan.PolicyFloor {
				f := here(tree, writes)
				if f != nil {
					f.Path = "/etc/claude-code/managed-settings.json"
				}
				return f
			})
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
