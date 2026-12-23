package superset

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/kernel/environ"
	"github.com/birdtable/skein/internal/kernel/layout"
	"github.com/birdtable/skein/internal/tooling/isolate"
	"github.com/birdtable/skein/internal/tooling/standin"
)

// An agent the Engine starts has its fleet's PATH and folders, which the
// start's context carries, and none of the Engine's own, whose login unit has
// a short PATH.
//
// What it costs when this fails: the agent finds no superset, so its note to
// a sleeping agent is posted and the wake fails.
func TestAnAgentTheEngineStartsHasItsFleetsPath(t *testing.T) {
	dir := fakeSuperset(t)
	fleets, short := isolate.TempDir(t), isolate.TempDir(t)
	folder := inherited()[1] // the first of skein's folders, after PATH
	vars := []string{
		"PATH=" + fleets, folder + "=/fleet/folder",
		"SKEIN_SUPERSET=" + os.Getenv("SKEIN_SUPERSET"), "SKEIN_FAKE_SUPERSET_DIR=" + dir,
	}
	t.Setenv("PATH", short)
	t.Setenv(folder, "/engine/folder")
	s := &Launcher{Run: Exec, Records: isolate.TempDir(t), Layout: func(string) string { return layout.Session }}
	if _, err := s.Start(environ.With(t.Context(), "", vars), "acme", "builder-2", cmd); err != nil {
		t.Fatal(err)
	}
	calls := calledSuperset(t, dir)
	for _, want := range []string{fleets, folder + "=/fleet/folder"} {
		if !strings.Contains(calls, want) {
			t.Errorf("the session's command lacks the fleet's %q:\n%s", want, calls)
		}
	}
	for _, no := range []string{short, "/engine/folder"} {
		if strings.Contains(calls, no) {
			t.Errorf("the session's command has the Engine's own %q:\n%s", no, calls)
		}
	}
}

// An agent v0.6.1 started has skein's wrapper first on PATH, no folder there
// that holds superset, and Superset's own folder by name. skein run in it
// finds the program in that folder's bin, and hands a session it starts a PATH
// with that bin and without the wrapper.
//
// What it costs when this fails: agents that run now can't wake others until
// each is started again.
func TestAnAgentAlreadyStartedFindsSuperset(t *testing.T) {
	t.Parallel()
	script, err := (&Launcher{Records: isolate.TempDir(t)}).agentScript("acme", "builder-2", "")
	if err != nil {
		t.Fatal(err)
	}
	ours, home, other := filepath.Dir(script), isolate.TempDir(t), isolate.TempDir(t)
	bin := filepath.Join(home, "bin")
	if err := os.MkdirAll(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	want := standin.Place(t, bin, "superset")
	path := filepath.Join(ours, "bin") + string(filepath.ListSeparator) + other
	old := environ.With(t.Context(), "", []string{"PATH=" + path, realHome + "=" + home, "SUPERSET_HOME_DIR=" + filepath.Join(ours, "home")})
	e, err := unwrapped(old)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := onPath(e); err != nil || got != want {
		t.Errorf("superset is %q, %v; want %q", got, err, want)
	}
	if got := e.Get("SUPERSET_HOME_DIR"); got != home {
		t.Errorf("superset runs with the folder %q, want Superset's own, %q", got, home)
	}
	if got, want := e.Get("PATH"), other+string(filepath.ListSeparator)+bin; got != want {
		t.Errorf("PATH is %q, want %q", got, want)
	}
}

// With no superset anywhere, an agent's skein says so by name: the wrapper on
// its PATH is not taken for the program.
func TestAnAgentWithNoSupersetIsToldSo(t *testing.T) {
	t.Parallel()
	script, err := (&Launcher{Records: isolate.TempDir(t)}).agentScript("acme", "builder-2", "")
	if err != nil {
		t.Fatal(err)
	}
	e, err := unwrapped(environ.With(t.Context(), "", []string{"PATH=" + filepath.Join(filepath.Dir(script), "bin"), realHome + "=" + isolate.TempDir(t)}))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := onPath(e); err == nil || !strings.Contains(err.Error(), ErrNoSuperset.Error()) {
		t.Errorf("superset is %q, %v; want %q", got, err, ErrNoSuperset)
	}
}

// What an agent types as superset runs the program its start found, though no
// folder on its PATH holds one; one that has gone since is looked for in
// Superset's own folder; and none at all is said, not left as sh's 127.
func TestWhatAnAgentTypesRunsTheProgramTheStartFound(t *testing.T) {
	t.Parallel()
	home, bin := supersetHome(t)
	inHome := filepath.Join(isolate.TempDir(t), "it's superset")
	if err := os.MkdirAll(filepath.Join(inHome, "bin"), 0o700); err != nil {
		t.Fatal(err)
	}
	shell, _, _ := strings.Cut(callText, "\n") // the line that names sh
	text := shell + "\necho \"in Superset's folder args=$*\"\n"
	if err := os.WriteFile(filepath.Join(inHome, "bin", "superset"), []byte(text), 0o700); err != nil {
		t.Fatal(err)
	}
	// all the wrapper needs, and never the machine's own superset
	tools := isolate.TempDir(t)
	if err := os.WriteFile(filepath.Join(tools, "dirname"), []byte(shell+"\necho \"${1%/*}\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	gone := filepath.Join(isolate.TempDir(t), "superset")
	for name, c := range map[string]struct{ found, home, want string }{
		"found":   {filepath.Join(bin, "superset"), home, "superset home=" + filepath.ToSlash(home) + " args=panes list"},
		"gone":    {gone, inHome, "in Superset's folder args=panes list"},
		"missing": {gone, home, ErrNoSuperset.Error()},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			script, err := (&Launcher{Records: isolate.TempDir(t)}).agentScript("acme", "builder-2", c.found)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			p := exec.CommandContext(ctx, "sh", filepath.ToSlash(filepath.Join(filepath.Dir(script), "bin", "superset")), "panes", "list") //nolint:gosec // the test's own script
			p.Env = append(testkit.Clean(os.Environ()), "PATH="+tools, realHome+"="+filepath.ToSlash(c.home))
			out, err := p.CombinedOutput()
			if missing := name == "missing"; (err != nil) != missing || !strings.Contains(string(out), c.want) {
				t.Errorf("said %q, %v; want %q", out, err, c.want)
			}
		})
	}
}
