package clitest

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/birdtable/go-files/appdirs"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A runCase is one acceptance case as hold and caseHome see it: a name of
// its own, what it was told, and its ends, run when the self-test says it
// ended. Everything else is the test it runs inside.
type runCase struct {
	testing.TB
	name string
	mu   sync.Mutex
	said []string
	ends []func()
}

func (c *runCase) Name() string     { return c.name }
func (c *runCase) Cleanup(f func()) { c.ends = append(c.ends, f) }
func (c *runCase) Errorf(format string, args ...any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.said = append(c.said, fmt.Sprintf(format, args...))
}

// end runs c's ends last first, as a test's cleanups run.
func (c *runCase) end() {
	for _, f := range slices.Backward(c.ends) {
		f()
	}
}

// told is what c was told, as one text.
func (c *runCase) told() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return strings.Join(c.said, "\n")
}

// sideBySide makes each of envs a run's environment at once, each for a
// case of its own, as cases under t.Parallel do, and is the cases, still
// running.
func sideBySide(t *testing.T, envs ...map[string]string) []*runCase {
	t.Helper()
	cases := make([]*runCase, len(envs))
	var wg sync.WaitGroup
	for i, env := range envs {
		cases[i] = &runCase{TB: t, name: fmt.Sprintf("%s/case-%d", t.Name(), i+1)}
		wg.Go(func() { runEnv(cases[i], env) })
	}
	wg.Wait()
	return cases
}

// #823: a run's home folders are its case's until the case ends. Two
// cases running side by side given one HOME, or one state folder, are
// told so by the folder's name, and a case that ends hands it on. The
// control: cases each with their own folders, one case running twice, and
// a case with its subtest are told nothing, and each case left to its
// own HOME has one, the same for each of its runs. The two cases run at
// once, so a hold that read or wrote its record unlocked reds under the
// race detector.
//
// What it costs when this fails: a parallel acceptance case shares a
// folder with another and passes or fails by which ran first, and nothing
// says why.
func TestTwoCasesGivenOneHomeAreToldItsName(t *testing.T) {
	home, state := t.TempDir(), t.TempDir()
	cases := sideBySide(t, map[string]string{VarHome: home}, map[string]string{VarHome: home})
	var told []string
	for _, c := range cases {
		if s := c.told(); s != "" {
			told = append(told, s)
		}
	}
	if len(told) != 1 || !strings.Contains(told[0], home+" is held by ") || !strings.Contains(told[0], "/case-") {
		t.Errorf("two cases given one HOME were told %q, want one told the folder and the case holding it", told)
	}
	for _, c := range cases {
		c.end()
	}

	two := sideBySide(t, map[string]string{VarState: state}, map[string]string{VarState: state})
	if a, b := two[0].told(), two[1].told(); a+b == "" || !strings.Contains(a+b, state+" is held by ") {
		t.Errorf("two cases given one state folder were told %q and %q", a, b)
	}
	two[0].end()
	two[1].end()

	after := sideBySide(t, map[string]string{VarHome: home})
	if s := after[0].told(); s != "" {
		t.Errorf("a case given a HOME the cases before it left was told %q", s)
	}
	after[0].end()

	own := sideBySide(t, nil, nil)
	for _, c := range own {
		if s := c.told(); s != "" {
			t.Errorf("a case with folders of its own was told %q", s)
		}
	}
	first, again := envOf(runEnv(own[0], nil))[VarHome], envOf(runEnv(own[0], nil))[VarHome]
	if first == "" || first != again || first == envOf(runEnv(own[1], nil))[VarHome] {
		t.Errorf("a case's own HOME is %q, then %q, and the other case's %q: want one per case, the same each run", first, again, envOf(runEnv(own[1], nil))[VarHome])
	}
	if s := own[0].told() + own[1].told(); s != "" {
		t.Errorf("a case running again was told %q", s)
	}
	parent := own[0]
	sub := &runCase{TB: t, name: parent.name + "/sub"}
	runEnv(sub, map[string]string{VarHome: first})
	if s := sub.told(); s != "" {
		t.Errorf("a subtest given its case's HOME was told %q", s)
	}
	sub.end()
	for _, c := range own {
		c.end()
	}
}

// Each run has a run folder of its own, where an Engine it starts puts its
// socket, unless the case names one, an empty one too.
//
// What it costs when this fails: the first case's Engine holds the one
// socket of the whole package, and every other case's ends as it starts.
func TestEachRunHasARunFolderOfItsOwn(t *testing.T) {
	t.Parallel()
	reads, err := appdirs.Sources(appdirs.XDG)
	if err != nil {
		t.Fatal(err)
	}
	if reads.Run == reads.State { // one variable moves both, so a run folder follows the state folder the case names
		one, two := Dirs(t, map[string]string{VarState: isolate.TempDir(t)}).Run, Dirs(t, map[string]string{VarState: isolate.TempDir(t)}).Run
		if one == "" || one == two {
			t.Errorf("two cases' run folders: %q and %q, want one each", one, two)
		}
		return
	}
	one, two := Dirs(t, nil).Run, Dirs(t, nil).Run
	if one == "" || one == two {
		t.Errorf("two runs' run folders: %q and %q, want one each", one, two)
	}
	if none := Dirs(t, map[string]string{VarRun: ""}).Run; none != "" {
		t.Errorf("a case that names no run folder got %s", none)
	}
}
