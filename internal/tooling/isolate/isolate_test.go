package isolate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/go-files/appdirs"
	"github.com/birdtable/go-testkit"
)

// TestMain keeps the run's environment out of the tests: only make's
// switches pass, and the tests have a HOME of their own. Started as
// printEnv, the test binary is child's program: it prints its environment
// and ends, on every system.
func TestMain(m *testing.M) {
	if len(os.Args) == 2 && os.Args[1] == printEnv {
		for _, kv := range os.Environ() { // not a child's environment: the child prints its own
			_, _ = os.Stdout.WriteString(kv + "\n") //nolint:forbidigo // the child's own output, which its test reads
		}
		os.Exit(0)
	}
	code, err := testkit.Main(m, testkit.Keep("SKEIN_GOLDEN", "SKEIN_SCREENS", "SKEIN_BENCH", "SKEIN_R7_ROSTER"))
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}

// printEnv is the one argument that makes the test binary print its
// environment, as child's program.
const printEnv = "printenv"

// child is the environment a child started with no environment of its
// test's has, by name: the test binary itself, started as printEnv.
func child(t *testing.T) map[string]string {
	t.Helper()
	out, code := Exec(t, "", nil, "", os.Args[0], printEnv)
	if code != 0 {
		t.Fatalf("env exited %d\n%s", code, out)
	}
	got := map[string]string{}
	for kv := range strings.SplitSeq(out, "\n") {
		if k, v, ok := strings.Cut(kv, "="); ok {
			got[k] = v
		}
	}
	if got["PATH"] == "" {
		t.Fatalf("a child given no environment has no PATH, so this proves nothing:\n%s", out)
	}
	return got
}

// plant sets vars as a variable of the run would be after Main, and fails t
// for each one a child is given.
func plant(t *testing.T, vars map[string]string) {
	t.Helper()
	for k, v := range vars {
		t.Setenv(k, v)
	}
	got := child(t)
	for k := range vars {
		if v, ok := got[k]; ok {
			t.Errorf("a child given no environment has %s=%s", k, v)
		}
	}
}

// The tests run inside agents skein started, and a variable of the agent's
// reaches no child a test starts without naming its environment.
//
// What it costs when this fails: every test that runs skein binds to the
// live agent, reads its brief from the machine's state, and fails the
// agent's pre-push check while a person's passes.
func TestAnAgentsVariablesReachNoTest(t *testing.T) { //nolint:paralleltest // serial: it sets the agent's variables
	plant(t, map[string]string{"SKEIN_AGENT": "builder-2", "SKEIN_PROJECT": "acme", "SKEIN_BIN": "/elsewhere/skein",
		"CLAUDE_CODE_SESSION_ID": "00000000-0000-0000-0000-000000000000"})
}

// A lander's git settings reach no child: git -c's GIT_CONFIG_PARAMETERS,
// GIT_CONFIG_COUNT and its keys, GIT_CONFIG_SYSTEM, and a hook's GIT_DIR and
// GIT_WORK_TREE.
//
// What it costs when this fails: a push that passes a credential helper
// with git -c, or a hook's GIT_DIR, fails tests that pass from a shell,
// as the v0.1.5 tag push did on the fleet's Linux box.
func TestALandersGitSettingsReachNoTest(t *testing.T) { //nolint:paralleltest // serial: it sets the lander's variables
	plant(t, map[string]string{"GIT_CONFIG_PARAMETERS": "'credential.helper=!gh auth git-credential'", "GIT_CONFIG_COUNT": "1",
		"GIT_CONFIG_KEY_0": "url.x.insteadOf", "GIT_CONFIG_VALUE_0": "https://github.com/", "GIT_CONFIG_SYSTEM": "/x",
		"GIT_DIR": "/x/.git", "GIT_WORK_TREE": "/x"})
}

// make goldens and make screens set SKEIN_GOLDEN and SKEIN_SCREENS for the
// run, and the private-names check its real roster, and a child keeps them
// as it drops the agent's.
//
// What it costs when this fails: make goldens and make screens write
// nothing, and the next change to a golden fails the check with no way to
// write it again; or the roster half of R7's check never runs.
func TestIsolateKeepsMakesSwitches(t *testing.T) {
	kept := map[string]string{"SKEIN_GOLDEN": "write", "SKEIN_SCREENS": "write", "SKEIN_R7_ROSTER": "/elsewhere/skein.toml"}
	for k, v := range kept {
		t.Setenv(k, v)
	}
	t.Setenv("SKEIN_AGENT", "builder-2")
	got := child(t)
	for k, v := range kept {
		if got[k] != v {
			t.Errorf("a child has %s=%q, want %q", k, got[k], v)
		}
	}
	if v, ok := got["SKEIN_AGENT"]; ok {
		t.Errorf("a child has SKEIN_AGENT=%s beside make's switches", v)
	}
}

// The tests have a HOME of their own that is no parent of the temp folders
// they make, and a child is given it.
//
// What it costs when this fails: with TMPDIR under HOME, skein writes a
// test's folders as "~/…" and a golden that wants the absolute path fails.
func TestIsolateGivesAHomeOfItsOwn(t *testing.T) {
	t.Parallel()
	home := os.Getenv(appdirs.HomeVar)
	if home == "" {
		t.Fatal("the tests have no HOME")
	}
	if rel, err := filepath.Rel(home, t.TempDir()); err == nil && !strings.HasPrefix(rel, "..") {
		t.Errorf("a temp folder %s is under HOME %s", t.TempDir(), home)
	}
	if got := child(t)[appdirs.HomeVar]; got != home {
		t.Errorf("a child's HOME is %q, the tests' %q", got, home)
	}
}
