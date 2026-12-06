package acceptance

import (
	"maps"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/registry"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// A command run in a folder with no skein.toml says what is missing,
// where it looked and how to fix it, and lists the fleets skein knows with
// the folder of each, where it said only "open skein.toml: no such file or
// directory".
//
// What it costs when this fails: the operator, in the wrong folder, is left
// unsure whether skein or their roster is broken.
func TestNoRosterSaysWhatIsMissingAndWhereTheFleetsAre(t *testing.T) {
	t.Parallel()
	dir, env, run := grown(t)
	empty, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if dir, err = filepath.EvalSymlinks(dir); err != nil {
		t.Fatal(err)
	}
	in := func(args ...string) clitest.Result { return clitest.RunIn(t, empty, env, args...) }

	r := in("status")
	if r.Code != ending.Code(ending.NotReady) || !strings.Contains(r.Out(), "no skein.toml in ") || !strings.Contains(r.Out(), "skein init makes one") || strings.Contains(r.Out(), "open skein.toml") {
		t.Errorf("no fleet known: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("init", "--project", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	if _, err := registry.RegisterIn(stateOf(env), "tidy", filepath.Join(dir, "skein.toml"), time.Now()); err != nil {
		t.Fatal(err)
	}
	// A second project, so none is the only one.
	more := t.TempDir()
	if r := clitest.RunIn(t, more, env, "init", "--project", "more", "--repo", "me/more", "--apply"); r.Code != 0 {
		t.Fatalf("init more: exit %d:\n%s", r.Code, r.Out())
	}
	if _, err := registry.RegisterIn(stateOf(env), "more", filepath.Join(more, "skein.toml"), time.Now()); err != nil {
		t.Fatal(err)
	}
	// each line is the person's own command, its agent and flags, with only
	// the project added
	for _, args := range [][]string{{"status"}, {"plan"}, {"check"}, {"adopt", "x", "--as", "y"}, {"park", "boss", "--apply"}} {
		r := in(args...)
		typed := strings.Join(args, " ")
		want := ending.Code(ending.NotReady) // nothing to run on until a roster loads
		if args[0] == "check" {
			want = ending.Code(ending.Failed) // check finds no roster as it finds any problem
		}
		if r.Code != want || !strings.Contains(r.Out(), "no skein.toml in "+empty) || !strings.Contains(r.Out(), "skein "+typed+" --project tidy\n") || !strings.Contains(r.Out(), "SKEIN_PROJECT=tidy skein "+typed+"\n") {
			t.Errorf("%v: exit %d:\n%s", args, r.Code, r.Out())
		}
	}
}

// A roster comes from --file, --project, SKEIN_FILE, SKEIN_PROJECT, the
// folder's skein.toml, then the one registered project, in that order: each
// case names two rosters, and the earlier one is the one plan reads.
//
// What it costs when this fails: a session skein started, which carries
// SKEIN_PROJECT, acts on whichever roster sits in its folder, or a person's
// --project loses to a variable they forgot they set.
func TestNoRosterNamedReadsTheFlagsTheEnvironmentTheFolderThenTheOneProject(t *testing.T) {
	t.Parallel()
	dir, env, run := grown(t)
	away := t.TempDir()
	more := t.TempDir()
	if r := run("init", "--project", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	if r := clitest.RunIn(t, more, env, "init", "--project", "more", "--repo", "me/more", "--apply"); r.Code != 0 {
		t.Fatalf("init more: exit %d:\n%s", r.Code, r.Out())
	}
	tidyFile, moreFile := filepath.Join(dir, "skein.toml"), filepath.Join(more, "skein.toml")
	if _, err := registry.RegisterIn(stateOf(env), "tidy", tidyFile, time.Now()); err != nil {
		t.Fatal(err)
	}
	// plan says the project it read in its first line
	planned := func(in string, vars map[string]string, args ...string) string {
		t.Helper()
		e := maps.Clone(env)
		maps.Copy(e, vars)
		out := clitest.RunIn(t, in, e, append([]string{"plan"}, args...)...).Out()
		for _, name := range []string{"tidy", "more"} {
			if strings.Contains(out, "plan "+name+":") {
				return name
			}
		}
		t.Errorf("plan %v in %s with %v read no roster:\n%s", args, in, vars, out)
		return ""
	}
	if got := planned(away, nil); got != "tidy" {
		t.Errorf("the one registered project: plan read %s", got)
	}
	if _, err := registry.RegisterIn(stateOf(env), "more", moreFile, time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		why  string
		vars map[string]string
		args []string
		want string
	}{
		{"the folder", nil, nil, "tidy"},
		{"SKEIN_PROJECT over the folder", map[string]string{"SKEIN_PROJECT": "more"}, nil, "more"},
		{"SKEIN_FILE over SKEIN_PROJECT", map[string]string{"SKEIN_FILE": moreFile, "SKEIN_PROJECT": "tidy"}, nil, "more"},
		{"--project over SKEIN_FILE", map[string]string{"SKEIN_FILE": moreFile}, []string{"--project", "tidy"}, "tidy"},
		{"--file over --project", nil, []string{"--file", moreFile, "--project", "tidy"}, "more"},
	} {
		if got := planned(dir, c.vars, c.args...); got != c.want {
			t.Errorf("%s: plan read %s, want %s", c.why, got, c.want)
		}
	}
}

// With several projects and none named, a command off a terminal, or in an
// agent's session at any terminal, offers no menu: it ends not ready, with
// the runnable lines, and never waits on a key. The menu itself, on a
// terminal, is the command package's test (TestTheRosterIsPickedFromSeveralProjectsOnlyWhenAsked):
// the binary here has no terminal to draw it on.
//
// What it costs when this fails: an agent's command, or a pipe, hangs on a
// menu nobody can answer.
func TestNoRosterNamedEndsNotReadyWithoutATerminalOrInAnAgentsSession(t *testing.T) {
	t.Parallel()
	_, env, _ := grown(t)
	away := t.TempDir()
	for _, name := range []string{"tidy", "more"} {
		in := t.TempDir()
		if r := clitest.RunIn(t, in, env, "init", "--project", name, "--repo", "me/"+name, "--apply"); r.Code != 0 {
			t.Fatalf("init %s: exit %d:\n%s", name, r.Code, r.Out())
		}
		if _, err := registry.RegisterIn(stateOf(env), name, filepath.Join(in, "skein.toml"), time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	agent := maps.Clone(env)
	agent["SKEIN_AGENT"] = "builder"
	for why, e := range map[string]map[string]string{"no terminal": env, "an agent's session": agent} {
		r := clitest.RunStdin(t, away, e, "", "status")
		if r.Code != ending.Code(ending.NotReady) || !strings.Contains(r.Out(), "skein status --project more\n") || !strings.Contains(r.Out(), "skein status --project tidy\n") {
			t.Errorf("%s: exit %d:\n%s", why, r.Code, r.Out())
		}
	}
}
