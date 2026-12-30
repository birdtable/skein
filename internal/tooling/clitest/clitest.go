// Package clitest builds the binary under test and runs it.
//
// A real package rather than a helper in a _test.go file, so any suite can
// call it, as the owner's other tools have it. Nothing under cmd/ imports
// this, so it never reaches the shipped binary: the linker keeps only what
// main can reach.
package clitest

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/go-gitrun/gitenv/gittest"
	"github.com/birdtable/go-proc/proc"
	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/adapters/dirs"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/tooling/standin"
)

// skein and claude are the two programs the suites run, each compiled once per
// test process, into a folder testkit.Main's restore removes. go build -cover
// is testkit's own where GOCOVERDIR is set.
var (
	skein  = testkit.Build("cmd/skein")                       //nolint:gochecknoglobals // one build per process
	claude = testkit.Build("internal/tooling/standin/claude") //nolint:gochecknoglobals // one build per process
)

// Binary compiles the real binary once per test process and returns its path.
//
// On first use rather than in TestMain, so a -run of a single test still gets
// it and a build failure surfaces on the test that needed it.
func Binary(t testing.TB) string {
	t.Helper()
	p, err := BinaryPath()
	if err != nil {
		t.Fatalf("could not build the binary under test:\n%v", err)
	}
	return p
}

// BinaryPath is Binary for what has no case, a TestMain: a failed build is
// the error.
func BinaryPath() (string, error) {
	if b := os.Getenv(binaryVar); b != "" { // a shard's child: the parent built it (Shard)
		return b, nil
	}
	return named()
}

// Warm builds skein and the claude stand-in, as Binary and FakeClaude do on
// first use, and is whether both built. A TestMain calls it before m.Run starts
// the tests' time limit, so the first test does not pay the builds on its own
// clock; a failed build still fails the first test that runs a binary, naming
// it. A shard's child has its parent's skein and builds only the stand-in.
func Warm() bool {
	ok := os.Getenv(binaryVar) != ""
	if !ok {
		_, err := named()
		ok = err == nil
	}
	return claude.Path() != "" && ok
}

// named is skein's build under the name skein. testkit names every program
// "binary", and a run takes the skein on its PATH, this folder first, for the
// installed one: under another name it writes a candidate's plugin and refuses
// a watch. A hard link in testkit's own folder, so its restore removes it too.
// It keeps the build's extension: go-proc starts no file Windows would hand to
// another program, and a skein with no .exe is one.
var named = sync.OnceValues(func() (string, error) { //nolint:gochecknoglobals // one link per process, as the build is
	p, err := built(skein)
	if err != nil {
		return "", err
	}
	link := filepath.Join(filepath.Dir(p), "skein"+filepath.Ext(p))
	return link, os.Link(p, link)
})

// built is where b's program is, or why it did not build: a Binary whose Path
// is empty runs nothing, and its Run says why.
func built(b *testkit.Binary) (string, error) {
	if p := b.Path(); p != "" {
		return p, nil
	}
	return "", errors.New(b.Run().Stderr)
}

// moduleRelative turns a module-relative path into one that works from a test
// package's own directory, by walking up to go.mod: the only answer that does
// not encode the depth of every caller.
func moduleRelative(path string) string {
	dir, err := os.Getwd()
	if err != nil {
		return path
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return filepath.Join(dir, path)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return path // no go.mod anywhere above, so let the build report it
		}
		dir = parent
	}
}

// Result is what one run left behind.
type Result struct {
	Stdout, Stderr string
	Code           int
}

// Out is stdout and stderr together, for the assertions that do not care which
// stream a line arrived on.
func (r Result) Out() string { return r.Stdout + r.Stderr }

// Run executes the binary in a folder of the test's own, confined.
func Run(t *testing.T, env map[string]string, args ...string) Result {
	t.Helper()
	return RunIn(t, t.TempDir(), env, args...)
}

// RunIn executes the binary in dir, with env overlaid on a copy of this
// process's environment as the package's Main lets it through
// (testkit.Clean), and the confinement.
//
// Its stdout is a pipe and never a terminal, which is the case a scheduled
// task and a log file see.
func RunIn(t *testing.T, dir string, env map[string]string, args ...string) Result {
	t.Helper()
	return RunStdin(t, dir, env, "", args...)
}

// RunStdin is RunIn with stdin, as a runtime hands a hook its payload. It
// runs through go-proc's proc.Run: the binary's tree is ended whole at the
// test's deadline or past maxOutput on either stream, and whatever it left
// running when it exited is ended with it, and named. The test's own
// end does not cut a run short, so one from a cleanup runs whole.
func RunStdin(t *testing.T, dir string, env map[string]string, stdin string, args ...string) Result {
	t.Helper()
	r, err := run(context.WithoutCancel(t.Context()), proc.Cmd{Path: Binary(t), Args: args, Dir: dir, Env: runEnv(t, env), Stdin: strings.NewReader(stdin), Timeout: timeoutFor(t)})
	if r.left {
		t.Logf("skein %s left a process running when it exited, ended with its run", strings.Join(args, " "))
	}
	endsEngines(t, r.Result)
	if err != nil {
		t.Fatalf("could not run the binary: %v", err)
	}
	return r.Result
}

// RunAt is RunIn for bin, a copy of skein in a folder of its own: what
// lies beside it is the case's alone, not every case's that runs Binary.
func RunAt(t *testing.T, bin, dir string, env map[string]string, args ...string) Result {
	t.Helper()
	return RunAtStdin(t, bin, dir, env, "", args...)
}

// RunAtStdin is RunAt with stdin, as a runtime hands a hook its payload.
func RunAtStdin(t *testing.T, bin, dir string, env map[string]string, stdin string, args ...string) Result {
	t.Helper()
	r, err := run(context.WithoutCancel(t.Context()), proc.Cmd{Path: bin, Args: args, Dir: dir, Env: runEnvFor(t, filepath.Dir(bin), env), Stdin: strings.NewReader(stdin), Timeout: timeoutFor(t)})
	endsEngines(t, r.Result)
	if err != nil {
		t.Fatalf("could not run %s: %v", bin, err)
	}
	return r.Result
}

// RunBinary is RunStdin for bin, a skein built elsewhere, as a release
// archive holds it, with no variable of the caller's: the same confinement, bin's folder first on
// PATH, and the same proc.Run, ended whole past timeout (the test's
// deadline when timeout is 0). A run that could not start or ran past its
// time is err, for the caller to name, never a fatal of its own.
func RunBinary(t *testing.T, bin, dir, stdin string, timeout time.Duration, args ...string) (Result, error) {
	t.Helper()
	if timeout <= 0 {
		timeout = timeoutFor(t)
	}
	r, err := run(context.WithoutCancel(t.Context()), proc.Cmd{Path: bin, Args: args, Dir: dir, Env: runEnvFor(t, filepath.Dir(bin), nil), Stdin: strings.NewReader(stdin), Timeout: timeout})
	endsEngines(t, r.Result)
	return r.Result, err
}

// startedEngine is what a command that started the Engine says of it.
var startedEngine = regexp.MustCompile(`started skein-engine as process (\d+)`)

// endsEngines ends, when t ends, each Engine r says its command started: it
// is detached, so it outlives the run, and no case's Engine may outlive the
// case. One the case stopped itself is nothing to end.
func endsEngines(t *testing.T, r Result) {
	t.Helper()
	for _, m := range startedEngine.FindAllStringSubmatch(r.Out(), -1) {
		pid, err := strconv.Atoi(m[1])
		if err != nil {
			t.Fatalf("the Engine's process %q: %v", m[1], err)
		}
		engine := standin.Note(pid) // now, while it is the one that was named
		t.Cleanup(func() {
			if end, err := engine.End(stopWithin); errors.Is(err, standin.ErrStartUnread) || (err != nil && len(end.Alive) > 0) {
				t.Errorf("the Engine at %d was not ended: %v", engine.PID, err)
			}
		})
	}
}

// maxOutput is how much of each stream a run keeps; a binary that writes more
// is ended, and its test fails naming why.
const maxOutput = 16 << 20

// timeoutFor is how long a run of t's may take: up to the test's deadline,
// less a margin for the test to fail by name, and noDeadline without one.
func timeoutFor(t *testing.T) time.Duration {
	t.Helper()
	end, ok := t.Deadline()
	if !ok {
		return noDeadline
	}
	return max(time.Until(end)-deadlineMargin, time.Second)
}

const (
	noDeadline     = 10 * time.Minute
	deadlineMargin = 5 * time.Second
)

// ran is one run's Result, and whether its binary left a process running
// when it exited.
type ran struct {
	Result
	left bool
}

// run runs c through proc.Run, as RunStdin does, its output held to
// maxOutput, ended with ctx too.
func run(ctx context.Context, c proc.Cmd) (ran, error) {
	c.MaxOutput = maxOutput
	c.AllowBreakaway = true // a session host skein starts breaks out of its run, as under a real Engine; off Windows this changes nothing
	r, err := proc.Run(ctx, c)
	out := ran{Result{Stdout: string(r.Stdout), Stderr: string(r.Stderr), Code: r.Code}, r.Left}
	var ended proc.Ended
	if errors.As(err, &ended) && ended.Why == proc.WhyDeadline {
		return out, fmt.Errorf("it ran past %s, so it was ended with every process it started", c.Timeout)
	}
	return out, err
}

// FakeTmuxDir is the folder of a case's home the fake tmux keeps its
// sessions in, where the case sets no SKEIN_FAKE_TMUX_DIR of its own.
const FakeTmuxDir = "fake-tmux"

// The keys a case names its folders by, in the env it gives a run, on every
// system: go-testkit's ChildEnv gives the run whichever variables its own
// system reads for that folder (folders), so a case names no system. A key is
// spelled as the variable Linux reads, since cases still write it out by hand.
const (
	VarHome   = "HOME"
	VarConfig = "XDG_CONFIG_HOME"
	VarState  = "XDG_STATE_HOME"
	VarData   = "XDG_DATA_HOME"
	VarCache  = "XDG_CACHE_HOME"
	VarRun    = "XDG_RUNTIME_DIR"
)

// confined is what a run reads unless the test says otherwise: Claude's
// session records from an empty folder of the test's own, never the
// machine's ~/.claude; claude, Superset, launchctl, systemctl and hatch skein's Go stand-ins,
// and tmux the same, placed for the case, never the machine's; no account switcher;
// git's config only what the test gives it; and no colour. Its folders are
// the test's own too (folders).
func confined(t testing.TB) map[string]string {
	t.Helper()
	home := caseHome(t)
	stand := standinsFor(t)
	return map[string]string{
		"CLAUDE_CONFIG_DIR": SignedIn(t, t.TempDir()),
		"SKEIN_CLAUDE":      stand["claude"],
		// gh is never the machine's: no ticket is read, and a held note is kept
		"SKEIN_GH": "/nonexistent/gh",
		// hatch only ever the fake: a clone reads armed, and nothing is installed
		"SKEIN_HATCH":     stand["hatch"],
		"SKEIN_CSWAP_DIR": filepath.Join(home, "no-switcher"),
		"NO_COLOR":        "1",
		// tmux only ever the fake, holding its sessions in the case's home,
		// the same folder for each of the case's runs: the child is no test
		// binary, so tmuxexec's own guard (testing.Testing) does not reach
		// it, and without this a plan listed the machine's sessions
		"SKEIN_TMUX":          stand["tmux"],
		"SKEIN_FAKE_TMUX_DIR": filepath.Join(home, FakeTmuxDir),
		// the fake tmux may be slow on a machine the other gates
		// load, never stuck: a minute, not the machine tmux's 10 s
		"SKEIN_TMUX_TIMEOUT": "60s",
		// Superset only ever the fake, holding nothing in a folder of the
		// test's own
		"SKEIN_SUPERSET":          stand["superset"],
		"SKEIN_FAKE_SUPERSET_DIR": t.TempDir(),
		// Orca only ever the fake, holding nothing in a folder of the
		// test's own
		"SKEIN_ORCA":          stand["orca"],
		"SKEIN_FAKE_ORCA_DIR": t.TempDir(),
		// launchd only ever the fake; the plists land in the case's own
		// HOME, the one folder go-proc/service writes them to
		"SKEIN_LAUNCHCTL":          stand["launchctl"],
		"SKEIN_FAKE_LAUNCHCTL_DIR": t.TempDir(),
		// systemd only ever the fake; the unit lands in the case's own
		// XDG_CONFIG_HOME
		"SKEIN_SYSTEMCTL":          stand["systemctl"],
		"SKEIN_FAKE_SYSTEMCTL_DIR": t.TempDir(),
		"XPC_SERVICE_NAME":         "",
	}
}

// folders is the environment of one run of t under env, its folders by what
// they are for: each the one env names by its key, else one of t's own. It
// returns the keys' folders beside it, as the run has them.
//
// The home is the case's own, the same for each of its runs and never another
// case's (#823): Main's is the whole package's, and a ~/.claude.json one
// case's start writes is not another's to read. git reads no host config: not
// the host's ~/.gitconfig, not one in its config folder, not the system's,
// whose insteadOf would send a test to github.com on the host's login. The
// global file is the case home's .gitconfig, which skein's git reads through
// gitrun's home, with no GIT_CONFIG_ variable; it holds one rewrite (noRemote).
//
// The config, state and data folders are new for each run: the harness's own
// would be shared by every parallel case. What skein measures again
// (facts/derived) is in the cache under the run's home, which ChildEnv puts
// there. The run folder is ChildEnv's too, new for each run and short: an
// Engine a run starts puts its socket in it, and with none in the package's one
// temp folder, where the first case's Engine holds the name and every other's
// ends. The temp folder stays the test process's, linked where that one is.
//
// Where the system keeps several of them in one folder, as Windows does, the
// state folder the case names is that folder, then its config, data, cache and
// run folder, the first it names: so a case that changes its home, or runs two
// machines, keeps each one's folders.
func folders(t testing.TB, env map[string]string) (*testkit.Env, map[string]string) {
	t.Helper()
	e := testkit.ChildEnv(t)
	home := env[VarHome]
	if _, named := env[VarHome]; !named {
		home = caseHome(t)
	}
	if filepath.IsAbs(home) {
		e.Set(testkit.Home, home)
	}
	e.Set(testkit.Temp, os.TempDir())
	keys := []struct {
		key   string
		role  testkit.Role
		fresh bool // new for each run, where ChildEnv's own is not
	}{
		{VarState, testkit.State, true},
		{VarConfig, testkit.Config, true},
		{VarData, testkit.Data, true},
		{VarCache, testkit.Cache, false},
		{VarRun, testkit.Runtime, false},
	}
	for _, k := range keys {
		if dir := env[k.key]; filepath.IsAbs(dir) && !e.IsSet(k.role) {
			e.Set(k.role, dir)
		}
	}
	at := map[string]string{VarHome: home}
	for _, k := range keys {
		if k.fresh && !e.IsSet(k.role) {
			e.Set(k.role, t.TempDir())
		}
		at[k.key] = e.Dir(k.role)
		if dir, named := env[k.key]; named {
			at[k.key] = dir
		}
	}
	return e, at
}

// gitconfigs is a lock for each home noRemote writes the .gitconfig of,
// for as long as the test binary runs.
var gitconfigs sync.Map //nolint:gochecknoglobals // one lock per home, shared by the cases side by side

// noRemote writes home's .gitconfig once for the case, by gittest's
// Rewrite: git never reaches github.com, since a clone or a reading of a
// roster repo's access asks home's no-remote folder instead, empty unless
// the test puts a repo there. gitrun drops every GIT_ variable, so
// the rewrite is the home's file and not GIT_CONFIG_COUNT.
// A home a test gives that is not a folder of its own, or already holds a
// .gitconfig, is the test's as it is. Cases side by side on one home
// write it one at a time, under the home's own lock: the second finds the
// file, and git's config lock never refuses it.
func noRemote(t testing.TB, home string) {
	t.Helper()
	if fi, err := os.Stat(home); err != nil || !fi.IsDir() || !filepath.IsAbs(home) || filepath.Clean(home) != home {
		return
	}
	v, _ := gitconfigs.LoadOrStore(home, new(sync.Mutex))
	if mu, ok := v.(*sync.Mutex); ok {
		mu.Lock()
		defer mu.Unlock()
	}
	if _, err := os.Lstat(filepath.Join(home, ".gitconfig")); err == nil {
		return
	}
	gittest.Rewrite(t, home, filepath.Join(home, "no-remote")+"/", "https://github.com/")
}

// SignedIn is home, a config home, with a .claude.json that names a made-up
// account, as one Claude is signed in to: a start there is not blocked for
// want of a login.
func SignedIn(t testing.TB, home string) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(home, ".claude.json"), []byte(`{"oauthAccount": {"emailAddress": "ops@example.com"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	return home
}

// FakeClaude is the claude stand-in for what has no case to place one for, a
// TestMain: standin's, built once per process. A failed build is the error,
// for the TestMain to end on.
func FakeClaude() (string, error) { return built(claude) }

// Claude is t's stand-in for claude, the one confined gives its runs
// (internal/tooling/standin): it prints fixtures and refuses every call but
// the two that read.
func Claude(t testing.TB) string {
	t.Helper()
	return standinsFor(t)["claude"]
}

// standinNames are the programs confined points at skein's Go stand-in.
// gh stays absent (no ticket is read).
func standinNames() []string {
	return []string{"claude", "superset", "orca", "launchctl", "tmux", "hatch", "systemctl"}
}

// standins is each case's stand-ins by name, placed once for the case and
// shared by its runs.
var standins sync.Map //nolint:gochecknoglobals // one entry per case, shared by its runs and dropped as it ends

// standinsFor is t's stand-ins, each in one folder of t's own, placed on
// t's first run: fake's Program copies the stand-in, built once per test
// binary, and records t's deadline as the latest it runs to.
func standinsFor(t testing.TB) map[string]string {
	t.Helper()
	if v, ok := standins.Load(t); ok {
		if m, ok := v.(map[string]string); ok {
			return m
		}
	}
	dir := t.TempDir()
	m := make(map[string]string, len(standinNames()))
	for _, name := range standinNames() {
		m[name] = standin.Place(t, dir, name)
	}
	if v, loaded := standins.LoadOrStore(t, m); loaded {
		if held, ok := v.(map[string]string); ok {
			return held // another run of t's placed them first; this folder goes with t
		}
	}
	t.Cleanup(func() { standins.Delete(t) })
	return m
}

// A Process is the binary running in the background, for a command that
// serves until it is stopped: a tree go-proc's proc.Start started, its
// stdout and stderr together in one file of the test's.
type Process struct {
	tree   proc.Tree
	output string
	once   sync.Once
	done   chan struct{}
	state  *os.ProcessState
	// left is each process of the tree, the leader apart, still running
	// once the leader had ended: what Stop ended and the test is told of.
	left []standin.Noted
	// unread names each of those left alone because its start was not read.
	unread []error
}

// runEnv is a run's environment: what this package's Main lets through
// (testkit.Clean) less every GIT_ variable, the confinement, then env; and
// the binary under test first on PATH, the installed skein, as a release's
// install leaves it, before a test's own PATH. Its home folders are t's until t ends (hold).
func runEnv(t testing.TB, env map[string]string) []string {
	t.Helper()
	return runEnvFor(t, filepath.Dir(Binary(t)), env)
}

// runEnvFor is runEnv with binDir, the folder of the skein a run starts,
// first on PATH.
func runEnvFor(t testing.TB, binDir string, env map[string]string) []string {
	t.Helper()
	// Main points git's global file into its own folder; a run's git reads
	// the case home's .gitconfig instead, and no GIT_ variable.
	// And no variable naming a build cache, which `go test` hands down: doctor
	// weighs each one, so every run of it walked the machine's own (#975).
	e, homes := folders(t, env)
	out := slices.DeleteFunc(e.Environ(), func(kv string) bool {
		k, _, _ := strings.Cut(kv, "=")
		return strings.HasPrefix(k, "GIT_") || slices.Contains(cacheKeys(), k)
	})
	for k, v := range confined(t) {
		if _, set := env[k]; !set {
			out = append(out, k+"="+v)
			homes[k] = v
		}
	}
	// what the case names comes last, so it wins as written, an empty folder too
	for k, v := range env {
		if k != "PATH" {
			out = append(out, k+"="+v)
			homes[k] = v
		}
	}
	hold(t, homes)
	noRemote(t, homes[VarHome])
	path, set := env["PATH"]
	if !set {
		path = os.Getenv("PATH")
	}
	return append(out, "PATH="+binDir+string(os.PathListSeparator)+path)
}

// Dirs is skein's folders as a run of t under env reads them (dirs.ReadHere
// over the run's variables). A case asks it where a run wrote and never joins
// an XDG variable and "skein" itself: not every system reads those variables.
func Dirs(t testing.TB, env map[string]string) paths.Dirs {
	t.Helper()
	vars := map[string]string{}
	for _, kv := range runEnv(t, env) {
		k, v, _ := strings.Cut(kv, "=")
		vars[k] = v
	}
	d, err := dirs.ReadHere(func(k string) string { return vars[k] })
	if err != nil {
		t.Fatalf("skein's folders under the run's environment: %v", err)
	}
	return d
}

// OnThisOS points env's config and data keys at the folders skein really uses
// on the system the suite runs, so a case that joins one of them and "skein"
// lands where skein writes. On Linux and macOS the keys already name those
// folders, and it changes nothing. On Windows the two are one folder with the
// state folder (folders), so both are pointed at it, read from skein's own
// resolver (Dirs) and never from GOOS. The state folder is left alone: on
// Windows it is <base>\skein\State, which no Join of a key and "skein" can
// name, so a case reads it through Dirs.
// It adjusts env in place and returns it, and is safe to call more than once.
func OnThisOS(t testing.TB, env map[string]string) map[string]string {
	t.Helper()
	d := Dirs(t, env)
	env[VarConfig] = filepath.Dir(d.Config)
	env[VarData] = filepath.Dir(d.Data)
	return env
}

// cacheKeys name the shared caches doctor weighs; with none set, a run
// looks for each under its case's HOME.
func cacheKeys() []string {
	return []string{"GOCACHE", "GOMODCACHE", "GOPATH", "GOLANGCI_LINT_CACHE"}
}

// homeKeys are the folders a run writes as its case's own: its HOME, its
// config, state and data folders, and Claude's config home (#823).
func homeKeys() []string {
	return []string{VarHome, VarConfig, VarState, VarData, "CLAUDE_CONFIG_DIR"}
}

// held is each live case's own HOME. Cases run side by side under
// t.Parallel, so it is read and written under mu.
var held = struct {
	mu    sync.Mutex
	homes map[string]string
}{homes: map[string]string{}}

// Home is the HOME t's runs have, unless t sets its own: where a run's
// ~/Library/LaunchAgents is.
func Home(t testing.TB) string {
	t.Helper()
	return caseHome(t)
}

// caseHome is t's own HOME, made at its first run and the same for each
// run after, until t ends.
func caseHome(t testing.TB) string {
	t.Helper()
	held.mu.Lock()
	defer held.mu.Unlock()
	if h, ok := held.homes[t.Name()]; ok {
		return h
	}
	h, name := t.TempDir(), t.Name()
	held.homes[name] = h
	t.Cleanup(func() {
		held.mu.Lock()
		defer held.mu.Unlock()
		delete(held.homes, name)
	})
	return h
}

// hold claims each home folder of a run's environment for t until t ends,
// through go-testkit's Claim, which fails t naming a folder another live case
// holds: two cases running side by side that write one folder pass or fail
// by which ran first (#823). A case and its subtests are one case, as they
// run in turn.
func hold(t testing.TB, env map[string]string) {
	t.Helper()
	var dirs []string
	for _, k := range homeKeys() {
		if env[k] != "" {
			dirs = append(dirs, env[k])
		}
	}
	testkit.Claim(t, dirs...)
}

// Start runs the binary in dir without waiting, and stops it when the test
// ends.
func Start(t *testing.T, dir string, env map[string]string, args ...string) *Process {
	t.Helper()
	return start(t, Binary(t), dir, runEnv(t, env), args...)
}

// StartBinary is Start for bin, a skein built elsewhere, as a release archive
// holds it, confined as RunBinary's runs are: no variable of
// the caller's, and bin's folder first on PATH.
func StartBinary(t *testing.T, bin, dir string, args ...string) *Process {
	t.Helper()
	return start(t, bin, dir, runEnvFor(t, filepath.Dir(bin), nil), args...)
}

// StartOther is Start for bin, another program of skein's built for the
// test (skein-engine), in the confinement Start gives skein with env: the
// same homes as t's runs of skein, and bin's folder first on PATH.
func StartOther(t *testing.T, bin, dir string, env map[string]string, args ...string) *Process {
	t.Helper()
	return start(t, bin, dir, runEnvFor(t, filepath.Dir(bin), env), args...)
}

// start runs bin in dir with env without waiting, and stops it when the test
// ends.
func start(t *testing.T, bin, dir string, env []string, args ...string) *Process {
	t.Helper()
	out, err := os.Create(filepath.Join(t.TempDir(), "output"))
	if err != nil {
		t.Fatalf("could not make the binary's output file: %v", err)
	}
	defer out.Close() //nolint:errcheck // the child holds its own copy
	// AllowBreakaway so a session host a started skein-engine's worker brings up
	// can leave the Engine's tree, as under a person's Engine;
	// off Windows this changes nothing.
	// A test killed by its time limit runs no cleanup, so the system ends the
	// tree. It ties it to the thread of control it knows: on Linux and macOS a
	// starter that execs itself ends the tree though its pid lives. A helper
	// only: an agent's session outlives what starts it and never has this.
	tree, err := proc.Start(proc.Detached{Path: bin, Args: args, Dir: dir, Env: env, Output: out, AllowBreakaway: true, EndWithParent: true})
	if err != nil {
		if tree.ID != "" {
			_ = proc.Stop(tree.ID) //nolint:errcheck // it is stopped either way
		}
		t.Fatalf("could not start the binary: %v", err)
	}
	p := &Process{tree: tree, output: out.Name(), done: make(chan struct{})}
	t.Cleanup(func() {
		p.Stop()
		if len(p.left) > 0 {
			pids := make([]int, len(p.left))
			for i, n := range p.left {
				pids[i] = n.PID
			}
			t.Errorf("%s left %d process(es) of its tree running after it ended (pids %v); they were ended, but the program must stop what it starts", filepath.Base(bin), len(pids), pids)
		}
		for _, err := range p.unread {
			t.Errorf("%s's %v", filepath.Base(bin), err)
		}
	})
	return p
}

// stopWithin is how long Stop waits on an interrupted process before it ends
// its tree: past the longest a skein-engine takes to end. That is 39 s where a
// fleet's loop ignores its end: its grace of 30 s and 5 s for an act of it in
// flight (internal/engine/host/worker), then 4 s for the databases
// (internal/engine/host/process).
const stopWithin = 50 * time.Second

// Stop interrupts the process, as a person's ^C does, and waits for it, up
// to stopWithin; past it the tree is ended whole.
func (p *Process) Stop() Result {
	select {
	case <-p.done:
		return p.result()
	default:
	}
	// The tree is read before the leader ends: once it has, nothing names
	// the children it leaves.
	pids, _ := proc.Pids(p.tree.ID) //nolint:errcheck // a tree not read has nothing to check after
	// Each start is noted now, so a pid given again meanwhile is left alone.
	var below []standin.Noted
	for _, pid := range pids {
		if pid != p.tree.Leader.Pid() {
			below = append(below, standin.Note(pid))
		}
	}
	go p.wait()
	_ = proc.Interrupt(p.tree.ID) //nolint:errcheck // a tree already gone is stopped
	select {
	case <-p.done:
	case <-time.After(stopWithin):
		_ = proc.Stop(p.tree.ID) //nolint:errcheck // the wait below says how it ended
		<-p.done
	}
	p.endLeft(below)
	return p.result()
}

// endLeft ends each of below, noted before the leader ended, that is still the
// process noted, and keeps it in left. A child that outlives its parent is a
// leak: an Engine's worker kept a day's memory this way.
func (p *Process) endLeft(below []standin.Noted) {
	for _, n := range below {
		end, err := n.End(5 * time.Second)
		switch {
		case errors.Is(err, standin.ErrStartUnread):
			p.unread = append(p.unread, err)
		case err == nil && len(end.Signalled) > 0:
			p.left = append(p.left, n)
		}
	}
}

// Wait waits for the process to end on its own, and is what it printed.
func (p *Process) Wait() Result {
	p.wait()
	return p.result()
}

// wait reaps the leader, once, and closes done.
func (p *Process) wait() {
	p.once.Do(func() {
		p.state, _ = p.tree.Leader.Wait() //nolint:errcheck // a state not read reads as -1 below
		close(p.done)
	})
}

// result is what the process printed and how it ended: both streams in
// Stdout, and -1 for an end not read or a signal.
func (p *Process) result() Result {
	code := -1
	if p.state != nil {
		code = p.state.ExitCode()
	}
	return Result{Stdout: p.Out(), Code: code}
}

// Pid is the process id of the program itself.
func (p *Process) Pid() int { return p.tree.Leader.Pid() }

// Out is what it has printed so far.
func (p *Process) Out() string {
	b, _ := os.ReadFile(p.output) //nolint:errcheck // nothing printed reads as ""
	return string(b)
}

// Pushed makes clone a git clone of a new bare remote, its branch pushed,
// as git would make it: gittest's Pair, a copy of the test process's one
// pair, which runs no git after the first (#178), its clone moved to
// clone, a folder the caller names (a fleet's agents folder), whose parent
// is made. The remote stays in Pair's own temp folder, which the clone's
// origin names.
func Pushed(t testing.TB, clone string) {
	t.Helper()
	_, made := gittest.Pair(t)
	if err := os.MkdirAll(filepath.Dir(clone), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(made, clone); err != nil {
		t.Fatal(err)
	}
}
