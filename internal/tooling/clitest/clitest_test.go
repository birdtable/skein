package clitest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/go-gitrun/gitenv"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// confinedKeys are what every run's environment holds of its own, whatever
// the test sets: the home, whose .gitconfig is git's global file,
// and the config and state folders, each in the temp folder.
func confinedKeys() []string {
	return []string{"HOME", "XDG_CONFIG_HOME", "XDG_STATE_HOME", "XDG_DATA_HOME"}
}

// envOf is env as a map, the last value of a key winning, as exec has it.
func envOf(env []string) map[string]string {
	m := map[string]string{}
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		m[k] = v
	}
	return m
}

// An acceptance run's git reads only the config the test gives it:
// HOME and the XDG folders are in the temp folder, the home's .gitconfig
// holds the one rewrite of github.com, and no GIT_CONFIG_ variable is set,
// since skein's git, through gitrun, reads none. A run's environment
// that leaves one of them out fails here.
//
// What it costs when this fails: a host's insteadOf for github.com sends an
// acceptance test's clone to the network on the host's own login, and the
// result is whose machine ran it.
func TestARunsGitReadsNoHostConfig(t *testing.T) {
	env := envOf(runEnv(t, nil))
	tmp, err := filepath.EvalSymlinks(os.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	under := func(k string) bool {
		v, err := filepath.EvalSymlinks(filepath.Dir(env[k]))
		if err != nil {
			v = filepath.Dir(env[k])
		}
		rel, err := filepath.Rel(tmp, v)
		return env[k] != "" && err == nil && !strings.HasPrefix(rel, "..")
	}
	for _, k := range confinedKeys() {
		if env[k] == "" {
			t.Errorf("a run's environment leaves %s out", k)
		}
	}
	for _, k := range confinedKeys() {
		if !under(k) {
			t.Errorf("%s = %q, not in the temp folder %s", k, env[k], tmp)
		}
	}
	for k := range env {
		if strings.HasPrefix(k, "GIT_CONFIG") {
			t.Errorf("a run's environment sets %s, which skein's git never reads", k)
		}
	}
	b, err := os.ReadFile(filepath.Join(env["HOME"], ".gitconfig"))
	if err != nil || !strings.Contains(string(b), "insteadOf = https://github.com/") {
		t.Errorf("the run's home holds no rewrite of github.com: %v\n%s", err, b)
	}
}

// 's control: a host whose HOME and XDG config hold an insteadOf for
// github.com, the rewrite a person's ssh setup plants, and whose
// GIT_CONFIG_GLOBAL and GIT_CONFIG_NOSYSTEM come in from the run that
// started the tests: git under a run's environment, as gitrun starts it
// (gitenv.Env with the run's HOME), does not follow it, and rewrites
// github.com only to the test's own folder.
//
// What it costs when this fails: the acceptance suite follows the host's
// rewrite to github.com.
func TestARunsGitDoesNotFollowTheHostsInsteadOf(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	host := t.TempDir()
	base := "git@github.com:"
	planted := "url." + base + ".insteadOf"
	gitconfig := "[url \"" + base + "\"]\n\tinsteadOf = https://github.com/\n"
	for _, f := range []string{filepath.Join(host, ".gitconfig"), filepath.Join(host, "xdg", "git", "config"), filepath.Join(host, "global")} {
		if err := os.MkdirAll(filepath.Dir(f), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte(gitconfig), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	buildFirst(t)
	isolate.Home(t, host)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(host, "xdg"))
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(host, "global"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "")
	// runEnv starts from testkit.Clean(os.Environ()), which leaves out every GIT_ variable
	env := runEnv(t, nil)
	home, err := gitenv.Home(envOf(env)["HOME"])
	if err != nil {
		t.Fatal(err)
	}
	c := exec.Command("git", "config", "--get-regexp", `^url\.`) //nolint:noctx // git config, read only
	c.Env, c.Dir = gitenv.Env(env, home...), t.TempDir()
	out, _ := c.Output() //nolint:errcheck // exit 1 is no match, which the check below reads
	got := string(out)
	if strings.Contains(got, base) || strings.Contains(strings.ToLower(got), strings.ToLower(planted)) {
		t.Errorf("git under a run's environment follows the host's rewrite:\n%s", got)
	}
	if !strings.Contains(got, ".insteadof https://github.com/") || strings.Count(got, "\n") != 1 {
		t.Errorf("git under a run's environment has not the test's one rewrite:\n%s", got)
	}
}

// buildFirst builds what a case's first run builds, skein and the stand-ins,
// for a case that then changes a variable a build reads: each is built once a
// process, so a build that failed under the case's value would fail every case
// after it.
func buildFirst(t *testing.T) {
	t.Helper()
	Binary(t)
	Claude(t)
}

// A run is handed no variable naming a build cache, whatever the test
// process has, and a case's own still reaches it.
//
// What it costs when this fails: every doctor in the suite walks the
// machine's own Go caches, seconds each, and reads outside its case.
func TestARunIsHandedNoCacheOfTheMachines(t *testing.T) { //nolint:paralleltest // it sets this process's variables
	buildFirst(t)
	for _, k := range cacheKeys() {
		t.Setenv(k, "/machine/"+k)
	}
	env := envOf(runEnv(t, map[string]string{"GOCACHE": "/case/gocache"}))
	for _, k := range cacheKeys()[1:] {
		if v, ok := env[k]; ok {
			t.Errorf("a run is handed %s=%s", k, v)
		}
	}
	if env["GOCACHE"] != "/case/gocache" {
		t.Errorf("the case's own GOCACHE reached the run as %q", env["GOCACHE"])
	}
}
