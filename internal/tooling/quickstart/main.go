// Command quickstart runs the README's quick start, line by line as it is
// written, against built skein and skein-engine on a fresh CI runner: the
// roster from its toml block, each repo a file:// bare repository its
// clone is sent to, and the claude stand-in as claude on PATH. A line that
// ends other than 0, or that prints none of a line the README shows it
// printing, is red; the home it prints reads as ~, as a README writes it. After up --apply --watch it waits for the Engine to
// answer under the user's systemd.
//
//	go run ./internal/tooling/quickstart <folder> [README.md]
//
// The folder holds skein, skein-engine and claude. It runs only on a GitHub
// Actions runner, where the home is the runner's own and goes with it: a
// stop, setup or up --apply of a built skein rewrites the machine's hooks
// and registers a login service, which no person's machine should take
// from a test. A stop is left to the acceptance harness: the stand-in
// plays no session that could stand down.
//
// It exits 0 when every line holds, 1 when one does not, and 2 when it
// could not run.
package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// engineWait is how long the Engine has to answer once the watch is handed.
const engineWait = 90 * time.Second

// quiet is git's flag for a step whose output says nothing.
const quiet = "--quiet"

func main() {
	args := append(os.Args[1:], "README.md")
	if len(args) < 2 || args[0] == "README.md" {
		say("usage: quickstart <folder holding skein, skein-engine and claude> [README.md]")
		os.Exit(2) //nolint:forbidigo // the tool's one exit
	}
	ctx := context.Background()         //nolint:forbidigo // the program's root context
	os.Exit(run(ctx, args[0], args[1])) //nolint:forbidigo // the tool's one exit
}

// say prints one line of the run.
func say(format string, a ...any) { fmt.Printf(format+"\n", a...) } //nolint:forbidigo // the run's log is its output

func run(ctx context.Context, bin, readme string) int {
	if os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("CI") != "true" { //nolint:forbidigo // where it runs
		say("quickstart: refused: it runs only on a CI runner, whose home goes with it")
		return 2
	}
	b, err := os.ReadFile(readme) //nolint:gosec // G304: the repo's own README
	if err != nil {
		say("quickstart: %v", err)
		return 2
	}
	roster, steps, err := quickStart(string(b))
	if err != nil {
		say("quickstart: %v", err)
		return 2
	}
	m, err := newMachine(ctx, bin, roster)
	if err != nil {
		say("quickstart: the machine could not be made: %v", err)
		return 2
	}
	red := 0
	for _, s := range steps {
		if s.args[0] == "stop" {
			say("\n$ skein %s\n  left to the acceptance harness: the stand-in claude plays no session to stand down", s.text)
			continue
		}
		out, code := m.skein(ctx, s.args...)
		say("\n$ skein %s\n%s[exit %d]", s.text, out, code)
		if code != 0 {
			say("RED: skein %s ended %d", s.text, code)
			red++
		}
		for _, l := range unshown(s, strings.ReplaceAll(out, m.home, "~")) { // a README writes the home as ~
			say("RED: skein %s printed no line that begins %q", s.text, l)
			red++
		}
		if strings.Contains(s.text, "--watch") && code == 0 {
			if err := m.engineAnswers(ctx); err != nil {
				say("RED: after skein %s: %v", s.text, err)
				red++
			}
		}
	}
	if out, code := m.skein(ctx, "down", "--apply"); code != 0 {
		say("\n(the fleet's down, after the run: exit %d)\n%s", code, out)
	}
	if red > 0 {
		say("\nquickstart: %d red", red)
		return 1
	}
	say("\nquickstart: every line of the README's quick start held (%d lines)", len(steps))
	return 0
}

// A machine is the runner's home with the roster's fleet in it.
type machine struct {
	bin, fleet, project, home string
	env                       []string
	ctx                       context.Context
}

// newMachine writes the roster into a git repository of its own, makes a
// bare repository for each repo the roster names, and has git send
// github.com's clones to them.
func newMachine(ctx context.Context, bin, roster string) (*machine, error) {
	home, err := os.UserHomeDir() //nolint:forbidigo // the runner's own home, which the run takes and the runner throws away
	if err != nil {
		return nil, err
	}
	here, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	root := filepath.Join(home, "quickstart")
	m := &machine{ctx: ctx, home: home, bin: bin, fleet: filepath.Join(root, "fleet"), project: project(roster), env: []string{
		"HOME=" + home,
		"PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH"),                    //nolint:forbidigo // the runner's tmux and git
		"XDG_RUNTIME_DIR=" + os.Getenv("XDG_RUNTIME_DIR"),                                   //nolint:forbidigo // the user's systemd
		"DBUS_SESSION_BUS_ADDRESS=" + os.Getenv("DBUS_SESSION_BUS_ADDRESS"),                 //nolint:forbidigo // as above
		"SKEIN_HATCH=" + filepath.Join(here, "internal/adapters/hatch/testdata/fake/hatch"), // a clone reads armed
		"SKEIN_GH=/nonexistent/gh",
		"NO_COLOR=1",
		"GIT_AUTHOR_NAME=quickstart", "GIT_AUTHOR_EMAIL=quickstart@example.com",
		"GIT_COMMITTER_NAME=quickstart", "GIT_COMMITTER_EMAIL=quickstart@example.com",
	}}
	if m.project == "" {
		return nil, errors.New("the roster names no project")
	}
	// signed in, as Claude's own config says it: the stand-in reads no login
	if err := os.WriteFile(filepath.Join(home, ".claude.json"), []byte(`{"oauthAccount": {"emailAddress": "ops@example.com"}}`), 0o600); err != nil {
		return nil, err
	}
	remotes := filepath.Join(root, "remotes")
	if err := m.git(home, "config", "--global", "url.file://"+remotes+"/.insteadOf", "https://github.com/"); err != nil {
		return nil, err
	}
	for _, repo := range append(repos(roster), "me/fleet") {
		if err := m.seed(filepath.Join(remotes, repo), filepath.Join(root, "seed", repo), "# "+repo+"\n"); err != nil {
			return nil, fmt.Errorf("%s: %w", repo, err)
		}
	}
	if err := m.git(root, "clone", quiet, "https://github.com/me/fleet", m.fleet); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(m.fleet, "skein.toml"), []byte(roster), 0o600); err != nil { //nolint:gosec // G703: a folder this run made under the runner's home
		return nil, err
	}
	for _, args := range [][]string{{"add", "skein.toml"}, {"commit", quiet, "-m", "the roster"}, {"push", quiet, "origin", "HEAD"}} {
		if err := m.git(m.fleet, args...); err != nil {
			return nil, err
		}
	}
	return m, nil
}

// seed makes a bare repository at bare whose main holds one commit, made in work.
func (m *machine) seed(bare, work, readme string) error {
	if err := m.git(filepath.Dir(work), "init", quiet, "--bare", "-b", "main", bare); err != nil {
		return err
	}
	if err := m.git(filepath.Dir(work), "init", quiet, "-b", "main", work); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(work, "README.md"), []byte(readme), 0o600); err != nil {
		return err
	}
	for _, args := range [][]string{{"add", "README.md"}, {"commit", quiet, "-m", "first"}, {"push", quiet, bare, "main"}} {
		if err := m.git(work, args...); err != nil {
			return err
		}
	}
	return nil
}

// engineAnswers is nil once status reads the Engine, within engineWait.
func (m *machine) engineAnswers(ctx context.Context) error {
	until := time.Now().Add(engineWait)
	for {
		out, _ := m.skein(ctx, "status", "--project", m.project)
		if !strings.Contains(out, "skein-engine did not answer") {
			say("  the Engine answers")
			return nil
		}
		if time.Now().After(until) {
			return fmt.Errorf("the Engine did not answer within %s:\n%s", engineWait, out)
		}
		time.Sleep(3 * time.Second)
	}
}

// skein runs the built skein in the fleet's folder: what it printed, both
// streams, and its exit code.
func (m *machine) skein(ctx context.Context, args ...string) (string, int) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	var out bytes.Buffer
	err := m.start(ctx, m.fleet, &out, filepath.Join(m.bin, "skein"), args...)
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit):
		return out.String(), exit.ExitCode()
	case err != nil:
		return out.String() + err.Error() + "\n", -1
	}
	return out.String(), 0
}

// git runs git in dir, its config the home's.
func (m *machine) git(dir string, args ...string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	var out bytes.Buffer
	if err := m.start(m.ctx, dir, &out, "git", args...); err != nil {
		return fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, out.String())
	}
	return nil
}

// start runs program in dir with the machine's environment, both its
// streams to out: the one place this tool starts a program (gate/runs.txt).
func (m *machine) start(ctx context.Context, dir string, out *bytes.Buffer, program string, args ...string) error {
	c := exec.CommandContext(ctx, program, args...) //nolint:forbidigo,gosec // cli.process.1, G204: a CI tool's own run of git and the skein it built, as runs.txt says
	c.Dir, c.Env, c.Stdout, c.Stderr = dir, m.env, out, out
	return c.Run()
}
