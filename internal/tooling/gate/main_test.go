package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/go-proc/proc"
	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

func TestMain(m *testing.M) {
	// a caller gives the name as it asked for it, with Windows's .exe or without
	if as := filepath.Base(os.Args[0]); as == "skein" || as == proc.LocalFileName("skein") {
		_, _ = os.Stderr.WriteString(noSkein + "\n") //nolint:forbidigo // the stand-in's own stderr, before any test runs
		os.Exit(1)
	} else if as == proc.LocalFileName(heldTool) {
		_, _ = os.Stdout.WriteString("up\n")    //nolint:forbidigo // the stand-in's own stdout, before any test runs
		_, _ = io.Copy(io.Discard, os.Stdin)    // it runs until its stdin ends
		_, _ = os.Stdout.WriteString("ended\n") //nolint:forbidigo // as above
		os.Exit(0)
	}
	machine.Wire() // the config files' reader, as cmd/skein wires it (wire_dirs.go)
	code, err := testkit.Main(tests(func() int {
		var err error
		if pinned.dir, err = os.MkdirTemp("", "gate-task-"); err != nil {
			panic(err)
		}
		defer func() { _ = os.RemoveAll(pinned.dir) }()
		return m.Run()
	}), testkit.Keep("SKEIN_GOLDEN", "SKEIN_SCREENS", "SKEIN_BENCH", "SKEIN_R7_ROSTER"), testkit.SelfOnPath("skein"))
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}

// heldTool is the name under which this test binary is a tool that runs until its stdin ends.
const heldTool = "held-tool"

// noSkein is what this test binary says under the name skein, where testkit.SelfOnPath links it. The
// Taskfile asks that name for the machine's jobs (skein job --json), and testkit only makes the link:
// with no answer here, before Main, each ask ran the whole suite again in a plant's folder.
const noSkein = "the tests' stand-in for skein: it has no jobs and does nothing"

// The program tests find as skein answers at once and runs no test, so the Taskfile reads a machine
// with no jobs, as on a hosted runner.
//
// What it costs when this fails: every task a test runs starts the package's tests over again.
func TestTheLinkedSkeinRunsNoTest(t *testing.T) {
	t.Parallel()
	ctx, stop := context.WithTimeout(t.Context(), 20*time.Second)
	defer stop()
	c := exec.CommandContext(ctx, "skein", "job", "--json")
	c.Dir, c.Env = isolate.TempDir(t), testkit.Clean(os.Environ())
	out, err := c.CombinedOutput()
	if x, ok := errors.AsType[*exec.ExitError](err); !ok || x.ExitCode() != 1 || strings.TrimSpace(string(out)) != noSkein {
		t.Errorf("skein job --json: %v\n%.600s\nwant exit 1 and %q", err, out, noSkein)
	}
}

// tests is the package's own setup and then its tests, run inside Main's
// isolation as m.Run is: what it sets in the environment is the tests'.
type tests func() int

// Run runs them.
func (f tests) Run() int { return f() }

// pinned is this test binary's own copies of the pinned go-task and hatch, each
// made once in a folder the package owns. The copy go tool -n names is in the
// shared build cache, which other checkouts' builds write: an exec of it while
// another process writes it fails "text file busy", and a fork lock in this
// process cannot hold a writer in another one (on the Linux box at load 22).
// The gate helper is built into the same folder once, for every plant (it was built
// per plant: 21 builds a run, most of the package's time on the box).
var pinned struct { //nolint:gochecknoglobals // one copy of each a test binary, made once, read by every test
	dir                 string
	task, hatch, helper pinnedCopy
	helperErr           string // why the gate helper could not be built
}

// pinnedCopy is one tool's copy in pinned's folder, made once.
type pinnedCopy struct {
	once sync.Once
	path string
}

// gateHelper is the gate helper, built once a test binary into the package's own folder;
// every plant runs it, and none writes it.
func gateHelper(t *testing.T) string {
	t.Helper()
	pinned.helper.once.Do(func() {
		// built into a folder, so go names the program as its system runs one
		dir := filepath.Join(pinned.dir, "gate-helper") + string(filepath.Separator)
		if out, code := isolate.Exec(t, root(t), nil, "", "go", "build", "-o", dir, "./internal/tooling/gate"); code != 0 {
			pinned.helperErr = "go build the gate helper: exit " + strconv.Itoa(code) + "\n" + out
			return
		}
		built, err := os.ReadDir(dir)
		if err != nil || len(built) != 1 {
			pinned.helperErr = fmt.Sprintf("go build the gate helper: %d programs in %s (%v)", len(built), dir, err)
			return
		}
		pinned.helper.path = filepath.Join(dir, built[0].Name())
	})
	if pinned.helper.path == "" {
		t.Fatal(pinned.helperErr)
	}
	return pinned.helper.path
}

// root is the clone, where the Taskfile, gate/ and tools/ are.
func root(t *testing.T) string {
	t.Helper()
	r, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// read is a file of the clone's, by its path from the root.
func read(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root(t), filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// taskBin is the pinned go-task, as go tool builds it from tools/task.mod,
// copied out of the build cache once into the package's own folder.
func taskBin(t *testing.T) string {
	t.Helper()
	return pinnedBin(t, &pinned.task, "task")
}

// hatchBin is the pinned hatch, as go tool builds it from tools/hatch.mod,
// copied out of the build cache once into the package's own folder.
func hatchBin(t *testing.T) string {
	t.Helper()
	return pinnedBin(t, &pinned.hatch, "hatch")
}

// toolPath is the program path go tool -n printed: its last line. isolate.Exec joins the two
// streams, and on a cold module cache go writes its "go: downloading" lines ahead of the path.
func toolPath(out string) string {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

// pinnedBin is tool's copy in pinned's folder, made the first time it is asked
// for from the program go tool builds from tools/<tool>.mod.
func pinnedBin(t *testing.T, c *pinnedCopy, tool string) string {
	t.Helper()
	c.once.Do(func() {
		out, code := isolate.Exec(t, root(t), nil, "", "go", "tool", "-n", "-modfile=tools/"+tool+".mod", tool)
		if code != 0 {
			t.Errorf("go tool -n %s: exit %d\n%s", tool, code, out)
			return
		}
		cached := toolPath(out)
		b, err := os.ReadFile(cached)
		if err != nil {
			t.Error(err)
			return
		}
		p := filepath.Join(pinned.dir, filepath.Base(cached))
		isolate.WriteProgram(t, p, b, 0o700)
		c.path = p
	})
	if c.path == "" {
		t.Fatalf("no copy of the pinned %s: see the first test that asked for it", tool)
	}
	return c.path
}

// task runs go-task in dir with args, and is what it printed and its exit.
func task(t *testing.T, dir string, env []string, args ...string) (string, int) {
	t.Helper()
	if env == nil {
		env = testkit.Clean(os.Environ())
	}
	return isolate.Exec(t, dir, env, "", taskBin(t), args...)
}

// A plant is a copy of the clone's Taskfile in a folder of the test's own,
// with members of the test's planted in it: its members and budgets files are
// the test's, its results go to its own folder, and the tools and the helper
// are the clone's. Nothing of the clone's is written.
type plant struct {
	dir, gate string
}

// A spec is what a plant holds: tasks (lines indented under tasks:) after the
// clone's own, its members and budgets lines, more files by their path, and an
// edit of the clone's Taskfile text, for a control that takes a line out.
type spec struct {
	tasks, members, budgets string
	files                   map[string]string
	edit                    func(string) string
}

// newPlant writes the copy.
func newPlant(t *testing.T, s spec) plant {
	t.Helper()
	dir := t.TempDir()
	p := plant{dir: dir, gate: gateHelper(t)}
	taskfile := read(t, "Taskfile.yml")
	if s.edit != nil {
		taskfile = s.edit(taskfile)
	}
	files := map[string]string{
		"Taskfile.yml": taskfile + "\n" + s.tasks,
		"members.yaml": "format: 1\nmembers:\n" + s.members,
		"budgets.yaml": "format: 1\nbudgets:\n" + s.budgets,
	}
	maps.Copy(files, s.files)
	for name, text := range files {
		f := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(f), 0o750); err != nil {
			t.Fatal(err)
		}
		isolate.WriteProgram(t, f, []byte(text), 0o700) // the plant's files are run as well as read
	}
	return p
}

// result is a file the plant's run left in its results folder, or "".
func (p plant) result(name string) string {
	b, err := os.ReadFile(filepath.Join(p.dir, "out", name))
	if err != nil {
		return ""
	}
	return string(b)
}

// run runs task in the plant with its paths set, then vars.
func (p plant) run(t *testing.T, env []string, task0 string, vars ...string) (string, int) {
	t.Helper()
	args := append([]string{task0,
		"ROOT=" + filepath.ToSlash(root(t)),
		"OUT=" + filepath.ToSlash(filepath.Join(p.dir, "out")),
		"MEMBERS=" + filepath.ToSlash(filepath.Join(p.dir, "members.yaml")),
		"BUDGETS=" + filepath.ToSlash(filepath.Join(p.dir, "budgets.yaml")),
		"GATE=" + filepath.ToSlash(p.gate),
		"PREBUILT=1",
	}, vars...)
	return task(t, p.dir, env, args...)
}

// member is a members file line for a planted member, on every system.
func member(id, tier string, cost int, extra string) string {
	return "  - {id: " + id + ", tier: " + tier + ", kind: other, run: " + id + ", cost: " + strconv.Itoa(cost) +
		", os: [darwin, linux, windows], net: false" + extra + "}\n"
}

// limit is a budgets file line.
func limit(id string, seconds int) string {
	return "  - {id: " + id + ", limit: " + strconv.Itoa(seconds) + ", reason: \"a plant\"}\n"
}

// textOf is a file's text, or "" when it is not there.
func textOf(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(b)
}
