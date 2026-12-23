package acceptance

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// rootFleet is two registered projects, alpha and beta, each in a folder of its
// own, and a folder that holds no roster. Two, so each step of the order is
// told from the next by the roster the plan names.
type rootFleet struct {
	env                  map[string]string
	stop                 func() // ends the Engine
	alpha, beta, nowhere string
}

func newRootFleet(t *testing.T) rootFleet {
	t.Helper()
	dir, env, _ := ungrown(t)
	stop := enginetest.Start(t, dir, env)
	f := rootFleet{env: env, stop: stop, alpha: t.TempDir(), beta: t.TempDir(), nowhere: t.TempDir()}
	for name, dir := range map[string]string{"alpha": f.alpha, "beta": f.beta} {
		if r := clitest.RunIn(t, dir, env, "fleet", "init", "--name", name, "--repo", "me/"+name, "--apply"); r.Code != 0 {
			t.Fatalf("init %s: exit %d:\n%s", name, r.Code, r.Out())
		}
		if r := clitest.RunIn(t, dir, env, "fleet", "init", "--apply"); r.Code != 0 { // over the roster it wrote, it registers it
			t.Fatalf("register %s: exit %d:\n%s", name, r.Code, r.Out())
		}
	}
	return f
}

func (f rootFleet) roster(name string) string {
	return filepath.Join(map[string]string{"alpha": f.alpha, "beta": f.beta}[name], "skein.toml")
}

// plan runs plan in dir with extra variables, as the order's rows do.
func (f rootFleet) plan(t *testing.T, dir string, vars map[string]string, args ...string) clitest.Result {
	t.Helper()
	env := map[string]string{}
	for k, v := range f.env {
		env[k] = v
	}
	for k, v := range vars {
		env[k] = v
	}
	return clitest.RunIn(t, dir, env, append([]string{"fleet", "start", "-n"}, args...)...)
}

// Each step of the order wins over the one after it, through the binary,
// and the plan's first line names the roster it used (hard rule 12):
// --file, --fleet, SKEIN_FILE, SKEIN_FLEET, the folder's skein.toml.
//
// What it costs when this fails: a command meant for one fleet runs on
// another, and an agent of the wrong project is started or stopped.
func TestTheRosterIsChosenInTheOrderTheCodeSays(t *testing.T) {
	t.Parallel()
	f := newRootFleet(t)
	rows := []struct {
		name string
		dir  string
		vars map[string]string
		args []string
		want string
	}{
		{"--file over --fleet", f.nowhere, nil, []string{"--file", f.roster("beta"), "--fleet", "alpha"}, "plan beta:"},
		{"--fleet over SKEIN_FILE", f.nowhere, map[string]string{"SKEIN_FILE": f.roster("beta")}, []string{"--fleet", "alpha"}, "plan alpha:"},
		{"SKEIN_FILE over SKEIN_FLEET", f.nowhere, map[string]string{"SKEIN_FILE": f.roster("beta"), "SKEIN_FLEET": "alpha"}, nil, "plan beta:"},
		{"SKEIN_FLEET over the folder's skein.toml", f.beta, map[string]string{"SKEIN_FLEET": "alpha"}, nil, "plan alpha:"},
		{"the folder's skein.toml", f.beta, nil, nil, "plan beta:"},
	}
	for _, c := range rows {
		if r := f.plan(t, c.dir, c.vars, c.args...); r.Code != 0 || !strings.Contains(r.Out(), c.want) {
			t.Errorf("%s: exit %d, want 0 and %q:\n%s", c.name, r.Code, c.want, r.Out())
		}
	}
}

// With one project registered and no skein.toml in the folder, that project
// is the roster and stderr says it was the only one.
//
// What it costs when this fails: a command run away from any fleet picks
// nothing, or picks a project with no word.
func TestTheOneRegisteredProjectIsTheRosterAndSaysSo(t *testing.T) {
	t.Parallel()
	_, env, _ := grown(t)
	dir, away := t.TempDir(), t.TempDir()
	for _, args := range [][]string{{"fleet", "init", "--name", "alpha", "--repo", "me/alpha", "--apply"}, {"fleet", "init", "--apply"}} {
		if r := clitest.RunIn(t, dir, env, args...); r.Code != 0 {
			t.Fatalf("%v: exit %d:\n%s", args, r.Code, r.Out())
		}
	}
	if r := clitest.RunIn(t, away, env, "fleet", "start", "-n"); r.Code != 0 || !strings.Contains(r.Out(), "plan alpha:") || !strings.Contains(r.Out(), "fleet alpha, the only one registered") {
		t.Errorf("the only project: exit %d:\n%s", r.Code, r.Out())
	}
}

// An unregistered --fleet is a usage error that says so, and a registry
// that cannot be read ends failed and says so, the roster never guessed.
//
// What it costs when this fails: a mistyped project name runs on whatever
// roster is nearest, or an unreadable registry reads as no projects.
func TestAnUnknownProjectIs64AndAnUnreadableRegistryIs69(t *testing.T) {
	t.Parallel()
	f := newRootFleet(t)
	if r := f.plan(t, f.alpha, nil, "--fleet", "ghost"); r.Code != ending.Code(ending.Usage) || !strings.Contains(r.Out(), "ghost: not a registered fleet") {
		t.Errorf("--fleet ghost: exit %d, want usage naming it:\n%s", r.Code, r.Out())
	}
	f.stop() // the Engine ran, and does not answer now: the registry is unread, never empty
	if r := f.plan(t, f.nowhere, nil, "--fleet", "beta"); r.Code != ending.Code(ending.Failed) || !strings.Contains(r.Out(), "could not read the list of fleets") {
		t.Errorf("an unreadable registry: exit %d, want failed saying so:\n%s", r.Code, r.Out())
	}
}

// From a subfolder of a fleet the plan is that fleet's, and says which
// skein.toml it took. In a folder with no fleet above it, and two that skein
// knows, it ends not ready, naming both.
//
// What it costs when this fails: a person in a fleet's own subfolder is told
// skein knows no fleet there, or the lines that name a fleet stop reaching a
// person who is lost.
func TestFromASubfolderTheFleetAboveIsTheRoster(t *testing.T) {
	t.Parallel()
	f := newRootFleet(t)
	sub := filepath.Join(f.alpha, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if r := f.plan(t, sub, nil); r.Code != 0 || !strings.Contains(r.Out(), "plan alpha:") || !strings.Contains(r.Out(), "no skein.toml in this folder: using ") {
		t.Errorf("a subfolder run: exit %d, want 0 and alpha's plan, saying which file it took:\n%s", r.Code, r.Out())
	}
	r := f.plan(t, f.nowhere, nil)
	if r.Code != ending.Code(ending.NotReady) || !strings.Contains(r.Out(), "no skein.toml in") || !strings.Contains(r.Out(), "name one of the fleets skein knows:") || !strings.Contains(r.Out(), "skein fleet start -n --fleet alpha") || !strings.Contains(r.Out(), "skein fleet start -n --fleet beta") {
		t.Errorf("a run with no fleet above: exit %d, want not ready naming both fleets:\n%s", r.Code, r.Out())
	}
}
