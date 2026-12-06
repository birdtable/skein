package acceptance

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/registry"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// skein runs from any folder: --project, SKEIN_PROJECT and SKEIN_FILE
// each name a roster, in that order after --file, and ahead of the folder's
// own skein.toml; the one registered project is used and said so; with
// several and none named, a command stops with lines that name one, and ends
// not ready where it used to say it and go on.
//
// What it costs when this fails: a skill's `skein send` from an agent's
// worktree finds no roster, though skein set SKEIN_PROJECT for it, or an
// operator has to cd into a fleet to run a command on it.
func TestSkeinRunsFromAnyFolderOnANamedProject(t *testing.T) {
	t.Parallel()
	dir, env, run := grown(t)
	if r := run("init", "--project", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	roster := filepath.Join(dir, "skein.toml")
	away, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	from := func(extra map[string]string, args ...string) clitest.Result {
		e := map[string]string{}
		for k, v := range env {
			e[k] = v
		}
		for k, v := range extra {
			e[k] = v
		}
		return clitest.RunIn(t, away, e, args...)
	}

	// No project registered: nothing to name, and the error says so.
	if r := from(nil, "status"); r.Code != ending.Code(ending.NotReady) || !strings.Contains(r.Out(), "skein init makes one") {
		t.Errorf("none registered: exit %d:\n%s", r.Code, r.Out())
	}
	if _, err := registry.RegisterIn(stateOf(env), "tidy", roster, time.Now()); err != nil {
		t.Fatal(err)
	}

	// The one registered project is used, and said.
	if r := from(nil, "status"); r.Code != 0 || !strings.Contains(r.Out(), "project tidy, the only one registered") {
		t.Errorf("one registered: exit %d:\n%s", r.Code, r.Out())
	}

	// A second one: nothing names either, so every command stops with lines to run.
	other := t.TempDir()
	if r := clitest.RunIn(t, other, env, "init", "--project", "other", "--repo", "me/other", "--apply"); r.Code != 0 {
		t.Fatalf("init other: exit %d:\n%s", r.Code, r.Out())
	}
	if _, err := registry.RegisterIn(stateOf(env), "other", filepath.Join(other, "skein.toml"), time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"status"}, {"stop", "builder"}, {"send", "builder", "hello"}} {
		r := from(nil, args...)
		typed := strings.Join(args, " ")
		if r.Code != ending.Code(ending.NotReady) || !strings.Contains(r.Out(), "skein "+typed+" --project tidy") || !strings.Contains(r.Out(), "SKEIN_PROJECT=other skein "+typed) || strings.Contains(r.Out(), " cd ") {
			t.Errorf("%v with two registered: exit %d:\n%s", args, r.Code, r.Out())
		}
	}

	// Each way of naming one reaches it; the project `plan` names is the one reached.
	reaches := func(want string, r clitest.Result, how string) {
		t.Helper()
		if (r.Code != 0 && r.Code != 2) || !strings.Contains(r.Out(), want) {
			t.Errorf("%s: exit %d, no %q in:\n%s", how, r.Code, want, r.Out())
		}
	}
	reaches("plan tidy", from(nil, "plan", "--project", "tidy"), "--project")
	reaches("plan tidy", from(map[string]string{"SKEIN_PROJECT": "tidy"}, "plan"), "SKEIN_PROJECT")
	reaches("plan tidy", from(map[string]string{"SKEIN_FILE": roster}, "plan"), "SKEIN_FILE")
	reaches("plan other", from(map[string]string{"SKEIN_PROJECT": "tidy"}, "plan", "--file", filepath.Join(other, "skein.toml")), "--file beats the env")
	reaches("plan other", from(map[string]string{"SKEIN_PROJECT": "tidy"}, "plan", "--project", "other"), "--project beats the env")

	skillCommandsReach(t, from)

	// The env beats the folder's own skein.toml.
	if r := clitest.RunIn(t, dir, mergeEnv(env, map[string]string{"SKEIN_PROJECT": "other"}), "plan"); (r.Code != 0 && r.Code != 2) || !strings.Contains(r.Out(), "plan other") {
		t.Errorf("env over the folder: exit %d:\n%s", r.Code, r.Out())
	}

	// A project it does not hold is named, and an unregistered --project is a usage error.
	if r := from(map[string]string{"SKEIN_PROJECT": "ghost"}, "status"); r.Code != ending.Code(ending.NotReady) || !strings.Contains(r.Out(), "SKEIN_PROJECT=ghost is not a registered project") {
		t.Errorf("unknown env: exit %d:\n%s", r.Code, r.Out())
	}
	if r := from(nil, "status", "--project", "ghost"); r.Code != ending.Code(ending.Usage) {
		t.Errorf("unknown --project: exit %d:\n%s", r.Code, r.Out())
	}
}

func mergeEnv(a, b map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range a {
		out[k] = v
	}
	for k, v := range b {
		out[k] = v
	}
	return out
}

// skillCommandsReach: the commands a skill runs from an agent's worktree get
// past the roster to the project SKEIN_PROJECT names.
func skillCommandsReach(t *testing.T, from func(map[string]string, ...string) clitest.Result) {
	t.Helper()
	for _, args := range [][]string{{"status"}, {"send", "builder", "hello"}, {"park", "builder"}, {"stop", "builder"}} {
		if r := from(map[string]string{"SKEIN_PROJECT": "tidy"}, args...); strings.Contains(r.Out(), "no skein.toml") || r.Code == ending.Code(ending.NotReady) {
			t.Errorf("%v from a folder with SKEIN_PROJECT=tidy: exit %d:\n%s", args, r.Code, r.Out())
		}
	}
}
