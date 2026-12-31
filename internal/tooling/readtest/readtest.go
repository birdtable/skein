// Package readtest is the made-up machine the view's tests read: the acme
// fleet's records and transcripts under internal/view/read/testdata, a
// process table, worktrees and a machine that stand in for the real ones,
// and a clock stopped at 13:00 UTC on 2026-10-21. Nothing under cmd/
// imports it.
package readtest

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-files/appdirs"

	"github.com/birdtable/skein/internal/adapters/account"
	"github.com/birdtable/skein/internal/adapters/gitread"
	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/adapters/runtime/claude/transcript"
	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/app/observe"
	observed "github.com/birdtable/skein/internal/app/observe/contract"

	"github.com/birdtable/skein/internal/app/projectscope"
	"github.com/birdtable/skein/internal/app/rostertree"
	formation "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/holdfake"
	"github.com/birdtable/skein/internal/view/read"
)

// Now is the fixtures' moment.
var Now = time.Date(2026, 10, 21, 13, 0, 0, 0, time.UTC)

// Root is internal/view/read/testdata, absolute.
func Root() string {
	_, file, _, _ := runtime.Caller(0) //nolint:dogsled // this file's own path
	return filepath.Join(filepath.Dir(file), "..", "..", "view", "read", "testdata")
}

// writtenHome is acme's home as the fixtures' files write it.
const writtenHome = "/acme-home"

// Home is acme's home on this system: writtenHome made absolute, since a
// roster's home that is not absolute is not where its agents' sessions run.
func Home() string {
	home, err := filepath.Abs(writtenHome)
	if err != nil {
		return writtenHome // no working folder: the home as written, which rehome leaves alone
	}
	return home
}

// Folder is the worktree of acme's agent name, as its session's record
// names it.
func Folder(name string) string { return filepath.Join(Home(), "agents", name) }

// Transcripts is the folder under claudeDir that Claude keeps the
// transcripts of acme's agent name in.
func Transcripts(claudeDir, name string) string { return transcript.Dir(claudeDir, Folder(name)) }

// runtimeName is the name a Claude session's process has in the table.
const runtimeName = "claude"

// Table is the fixtures' process table: hub's claude with an MCP server
// and a shell running go, shop-lead's with a server it may not read, and a
// session no roster declares.
func Table() proc.Table {
	return proc.Table{
		1:    {PID: 1, Name: "first", Start: "Sat Oct 17 18:53:10 2026"},
		4101: {PID: 4101, PPID: 1, Name: runtimeName, Start: "Wed Oct 21 11:00:00 2026", RSS: 520 << 20, CPU: 4.2},
		4188: {PID: 4188, PPID: 4101, Name: "node", Start: "Wed Oct 21 11:00:02 2026", RSS: 60 << 20, CPU: 0.1},
		4190: {PID: 4190, PPID: 4101, Name: "zsh", Start: "Wed Oct 21 12:50:00 2026", RSS: 3 << 20, CPU: 0},
		4191: {PID: 4191, PPID: 4190, Name: "go", Start: "Wed Oct 21 12:50:01 2026", RSS: 140 << 20, CPU: 80},
		4202: {PID: 4202, PPID: 1, Name: runtimeName, Start: "Wed Oct 21 11:05:00 2026", RSS: 300 << 20, CPU: 1.5},
		4250: {PID: 4250, PPID: 4202, Name: "github-mcp-server", Start: "Wed Oct 21 11:05:02 2026", RSS: 40 << 20, CPU: 0},
		4303: {PID: 4303, PPID: 1, Name: runtimeName, Start: "Wed Oct 21 10:00:00 2026", RSS: 200 << 20, CPU: 0.4},
	}
}

var footprints = map[int]int64{4101: 380 << 20, 4188: 55 << 20, 4190: 2 << 20, 4191: 120 << 20, 4202: 250 << 20, 4303: 100 << 20}

// Footprint is each fixture process's, and unread for shop-lead's server.
func Footprint(pid int) (int64, error) {
	if b, ok := footprints[pid]; ok {
		return b, nil
	}
	return 0, errors.New("operation not permitted")
}

// Git is each agent's worktree: hub's clean and pushed, builder-2's dirty
// on a branch with no upstream, and every other folder not there.
func Git(_ context.Context, dir string) (gitread.State, error) {
	zero, three := 0, 3
	switch dir {
	case Folder("hub"):
		return gitread.State{Branch: "main", Dirty: &zero, Unpushed: &zero}, nil
	case Folder("builder-2"):
		return gitread.State{Branch: "ticket-41", Dirty: &three, Why: "the branch has no upstream, so what is unpushed is not known"}, nil
	}
	return gitread.State{}, errors.New("stat " + dir + ": no such file or directory")
}

// Machine is a 64 GB machine of 10 cores with no swap in use.
func Machine() spec.MachineInfo {
	var swap int64
	return spec.MachineInfo{RAM: 64 << 30, Cores: 10, Swap: &swap, Pressure: "normal",
		Unread: []string{"memory in use: macOS gives it only through the Mach host calls"}}
}

// Phase is acme's phase file, read, and tidy's skein.toml, which has no
// [phase]: always building.
func Phase(_ context.Context, f *formation.Formation) spec.PhaseSight {
	if f.Project != "acme" {
		return spec.PhaseSight{}
	}
	return spec.PhaseSight{Configured: true, Name: "building", Since: "2026-10-19T11:00:00Z"}
}

// Projects are acme and tidy, both read, and a registered project whose
// file is gone.
func Projects() ([]projectscope.Project, error) {
	var out []projectscope.Project
	for _, name := range []string{"acme", "tidy"} {
		file := filepath.Join(Root(), name, "skein.toml")
		f, err := load(file)
		if err != nil {
			return nil, err
		}
		out = append(out, projectscope.Project{Name: name, File: file, Status: projectscope.OK, Formation: f})
	}
	out = append(out, projectscope.Project{Name: "gone", File: "/nowhere/skein.toml", Status: projectscope.Missing,
		Err: errors.New("/nowhere/skein.toml is not there any more")})
	return out, nil
}

// load is the roster at file with its home this system's (Home): the file
// as it is where that is the home it writes.
func load(file string) (*formation.Formation, error) {
	home := Home()
	if home == writtenHome {
		return rostertree.LoadRoster(paths.Dirs{}, file)
	}
	b, err := os.ReadFile(file) //nolint:gosec // a fixture
	if err != nil {
		return nil, err
	}
	// A literal string: a backslash in it is the path's own.
	return rostertree.ParseRoster(file, []byte(strings.Replace(string(b), `"`+writtenHome+`"`, "'"+home+"'", 1)))
}

// writtenCwd is a session record's folder under writtenHome.
var writtenCwd = regexp.MustCompile(`"cwd": "` + writtenHome + `([^"]*)"`)

// rehome moves the copy of Claude's folder at claude from writtenHome to
// Home: each session record's folder, and each transcript folder's name,
// which Claude derives from the folder's path (transcript.Dir).
func rehome(claude string) error {
	home := Home()
	if home == writtenHome {
		return nil
	}
	records, err := filepath.Glob(filepath.Join(claude, "sessions", "*.json"))
	if err != nil {
		return err
	}
	for _, record := range records {
		b, err := os.ReadFile(record) //nolint:gosec // the test's own copy
		if err != nil {
			return err
		}
		moved := writtenCwd.ReplaceAllFunc(b, func(m []byte) []byte {
			cwd, _ := json.Marshal(filepath.Join(home, filepath.FromSlash(string(writtenCwd.FindSubmatch(m)[1])))) //nolint:errcheck,errchkjson // a string marshals
			return append([]byte(`"cwd": `), cwd...)
		})
		if err := os.WriteFile(record, moved, 0o600); err != nil { //nolint:gosec // G703: the test's own copy, a file Glob found in it
			return err
		}
	}
	was := filepath.Base(transcript.Dir(claude, writtenHome))
	folders, err := filepath.Glob(filepath.Join(claude, "projects", was+"-*"))
	if err != nil {
		return err
	}
	for _, folder := range folders {
		rest := strings.TrimPrefix(filepath.Base(folder), was)
		if err := os.Rename(folder, transcript.Dir(claude, home)+rest); err != nil {
			return err
		}
	}
	return nil
}

// Config is the reader over the fixtures. It sets the variable this system
// reads the state folder from to an empty folder of the test's own, and
// reads Claude's folder from a copy of the test's own, each transcript
// last written when its last line says, as Claude's would be.
func Config(t testing.TB) read.Config {
	t.Helper()
	state := t.TempDir()
	from, err := appdirs.Sources(appdirs.XDG)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(from.State, state)
	root := Root()
	claude := t.TempDir()
	if err := Copy(filepath.Join(root, "claude"), claude); err != nil {
		t.Fatal(err)
	}
	if err := rehome(claude); err != nil {
		t.Fatal(err)
	}
	holdfake.Wire(t, filepath.Join(state, "skein")) // the made-up fleet holds nobody, until a test says
	return read.Config{
		ClaudeDir:    claude,
		CswapDir:     filepath.Join(root, "..", "..", "..", "adapters", "account", "cswap", "testdata", "cswap"),
		ClaudeHome:   claude,
		ReadAccounts: account.Sight,
		Binding:      bound.Read,
		Observe:      observe.Port{},
		Dirs:         paths.Dirs{State: filepath.Join(state, "skein")}, // the state folder the environment names, as Default reads it
		MachineFile:  filepath.Join(root, "machine.toml"),
		MachineView:  rostertree.ReadMachineView,
		Projects:     Projects,
		Now:          func() time.Time { return Now },
		Procs:        func() (proc.Table, error) { return Table(), nil },
		Footprint:    Footprint,
		ProcStart:    proc.When,
		Git:          Git,
		Machine:      Machine,
		Phase:        Phase,
		Shown:        Shown,
		LastRound:    LastRound,
		ProcTTL:      time.Second,
		GitTTL:       time.Second,
		HomeGitTTL:   time.Second,
	}
}

// LastRound is the made-up fleets' last round, half a minute ago.
func LastRound(*formation.Formation) (observed.Round, error) {
	return observed.Round{Ended: Now.Add(-30 * time.Second), Late: 2 * time.Minute}, nil
}

// Paned is Shown with agent's pane in its row.
func Paned(agent string, pane *spec.ShownPane) func(context.Context, string) ([]spec.AgentShown, error) {
	return func(ctx context.Context, project string) ([]spec.AgentShown, error) {
		rows, err := Shown(ctx, project)
		for i := range rows {
			if rows[i].Agent == agent {
				rows[i].Pane = pane
				return rows, err
			}
		}
		return append(rows, spec.AgentShown{Agent: agent, Pane: pane}), err
	}
}

// Shown is the made-up machine's rows of its agents: the contexts acme's
// transcripts hold, as a round of its fleet reads them.
func Shown(_ context.Context, project string) ([]spec.AgentShown, error) {
	if project != "acme" {
		return nil, nil
	}
	return []spec.AgentShown{
		{Agent: "hub", Context: &spec.ShownContext{Used: new(161408), Limit: 400_000}},
		{Agent: "shop-lead", Context: &spec.ShownContext{Used: new(31106), Limit: 300_000}},
		{Agent: "builder-2", Context: &spec.ShownContext{Used: new(26009), Limit: 200_000}},
	}, nil
}

// Exists is whether path is there: the fixtures must be, or a test reads
// nothing and passes.
func Exists(t testing.TB, path string) {
	t.Helper()
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("the fixture %s is not there: %v", path, err)
	}
}

// lastStamp is the newest timestamp a transcript's lines hold.
var lastStamp = regexp.MustCompile(`"timestamp":\s*"([^"]+)"`)

// Copy copies the folder src to dst, a transcript's time set to its last
// line's.
func Copy(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o700)
		}
		b, err := os.ReadFile(p) //nolint:gosec // a fixture
		if err != nil {
			return err
		}
		if err := os.WriteFile(target, b, 0o600); err != nil {
			return err
		}
		var newest time.Time
		for _, m := range lastStamp.FindAllSubmatch(b, -1) {
			if t, err := time.Parse(time.RFC3339Nano, string(m[1])); err == nil && t.After(newest) {
				newest = t
			}
		}
		if newest.IsZero() {
			return nil
		}
		return os.Chtimes(target, newest, newest)
	})
}
