package hook

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-files/appdirs"

	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/adapters/runtime/claude"
	"github.com/birdtable/skein/internal/app/hooks"
	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/facts/runlog"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/contract"
)

var at = time.Date(2026, 10, 21, 2, 14, 0, 0, time.UTC)

// The phase files the tests hand the fake source.
var phases = map[string]string{
	"building": `{"phase":"building","since":"2026-10-20","decision":"acme-11"}`,
	"night":    `{"phase":"night","since":"2026-10-20","decision":"acme-14","why":"the fleet runs unattended until 07:00"}`,
	"paused":   `{"phase":"paused","since":"2026-10-21","decision":"acme-12","why":"the fleet waits for a ruling"}`,
	"unread":   ``,
}

var logs = runlog.Fake{Logs: map[string]string{
	"docs/runs/2026-10-20.md":      "# Run log\n\n- NOW (hub): acme#12, the leads have their queues\n",
	"docs/runs/shop/2026-10-21.md": "## builder-2\n- NOW (builder-2): ticket #41 gated at 3f2a9c1, review asked of shop-lead\n",
}}

// fixture is a hook's world: the acme tree, a phase, the run logs, and
// what was recorded, bound and printed.
type fixture struct {
	t        *testing.T
	d        Deps
	phase    *observe.FakePhase
	events   []spec.SpoolEvent
	bindings []state.Binding
	out, err bytes.Buffer
	outgoing []string
	outErr   error
	loadErr  error
}

// skeinAt is skein's own path, as a start hands it to the plugin.
const skeinAt = "/box/bin/skein"

// socketOf is the address of the session pid runs, as Claude writes one.
func socketOf(pid int) string { return fmt.Sprintf("uds:/box/socks/%d.sock", pid) }

// folderVars is the variable that moves each of skein's folders on this
// system.
func folderVars() appdirs.Folders {
	vars, err := appdirs.Sources(appdirs.XDG)
	if err != nil {
		panic(err) // the layout is one appdirs has
	}
	return vars
}

// fixtureDirs is the folders newFixture names in the environment, for a
// payload that is handed only the test.
func fixtureDirs() paths.Dirs {
	return paths.Dirs{State: filepath.Join(os.Getenv(folderVars().State), "skein"), Data: "/data/skein"}
}

func newFixture(t *testing.T, agent, ph string) *fixture {
	t.Helper()
	stateDir := t.TempDir()
	vars := folderVars()
	t.Setenv(vars.Data, "/data")
	t.Setenv(vars.State, stateDir) // last: one variable moves both where the system has one for all
	x := &fixture{t: t, phase: &observe.FakePhase{Body: []byte(phases[ph])}}
	dirs := paths.Dirs{State: filepath.Join(stateDir, "skein"), Data: "/data/skein"} // the folders the environment above names
	if ph == "unread" {
		x.phase.Err = errors.New("git fetch: could not read from remote repository")
	}
	x.d = Deps{Read: claude.ReadEvent, Encode: claude.Encode, EncodeDeny: claude.EncodeDeny, Says: &claude.Claude{}, Out: &x.out, Err: &x.err, Deps: hooks.Deps{
		Now: func() time.Time { return at }, Ctx: context.Background(),
		Env:   Env{Project: "acme", Agent: agent, StartID: "01JAB3G0C4M7N2P5Q8R1S6T9V3", Config: "3f2a9c1d0e4b", PID: 0},
		Dirs:  dirs,
		Sends: &contract.Kept{},
		Load: func(string) (*Project, error) {
			if x.loadErr != nil {
				return nil, x.loadErr
			}
			tr, err := rostertree.Load(rostertree.Paths{Roster: "testdata/acme/skein.toml", Machine: "testdata/machine.toml"})
			if err != nil {
				return nil, err
			}
			return &Project{Tree: tr}, nil
		},
		Redaction: hooks.RedactionOf,
		Phase:     func(*roster.Formation) (observe.PhaseSource, error) { return x.phase, nil },
		Runs:      func(*roster.Formation, roster.Runs) (runlog.Source, error) { return logs, nil },
		Proofs:    proofsOf,
		Outgoing:  func(context.Context, string) ([]string, error) { return x.outgoing, x.outErr },
		Remote:    func(context.Context, string) (string, error) { return "", errors.New("no origin") },
		Branch:    func(_ context.Context, dir string) string { return "skein/" + filepath.Base(dir) },
		Watchers:  []Watcher{&Inbox{Dirs: dirs}},
		// a fixture's pid is made up, and a process of this machine may have it
		PIDStart: func(int) (string, error) { return "", proc.ErrGone },
		Record:   func(_ paths.Dirs, e spec.SpoolEvent) error { x.events = append(x.events, x.takeIn(e)); return nil },
		Bind:     func(_ paths.Dirs, b state.Binding) error { x.bindings = append(x.bindings, b); return nil },
	}}
	x.d.AtBind.Sleep = func(time.Duration) {} // the bind's wake waits for no clock
	return x
}

// takeIn is e as the Engine takes it in: a session's start keeps its
// agent's binding through the fixture's Bind, over the one its Bound reads,
// as the Engine's writer does (hooks.BindAtStart), its data saying what was
// kept.
func (x *fixture) takeIn(e spec.SpoolEvent) spec.SpoolEvent {
	if e.Kind != spec.SpoolSessionStart {
		return e
	}
	old, err := state.Binding{}, state.ErrNoBinding
	if x.d.Bound != nil {
		old, err = x.d.Bound(x.d.Dirs, e.Project, e.Agent)
	}
	alive := x.d.Alive
	if alive == nil {
		alive = proc.Alive
	}
	b, put, note := hooks.BindAtStart(e, old, err, alive)
	if put && x.d.Bind != nil {
		_ = x.d.Bind(x.d.Dirs, b) // the Engine's write, which the hook never waits on
	}
	if note != "" {
		e.Data = maps.Clone(e.Data)
		e.Data["binding"] = note
	}
	return e
}

// run runs one event with payload, and returns the exit code.
func (x *fixture) run(event, guard, payload string) int {
	x.out.Reset()
	x.err.Reset()
	x.d.In = strings.NewReader(payload)
	return Run("claude", event, guard, x.d)
}

func (x *fixture) kinds() []string {
	var out []string
	for _, e := range x.events {
		out = append(out, e.Kind)
	}
	return out
}

// golden compares got with testdata/golden/name, and writes it under
// SKEIN_GOLDEN=write (make goldens).
func golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", "golden", name)
	got = scrubDirs(got)
	if os.Getenv("SKEIN_GOLDEN") == "write" {
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path) //nolint:gosec // the test's own golden file
	if err != nil {
		t.Fatalf("%s: %v (make goldens writes it)", path, err)
	}
	if got != string(want) {
		t.Errorf("%s is not what is printed now (make goldens writes it again):\n--- got\n%s\n--- want\n%s", name, got, want)
	}
}

// scrubDirs is s with the fixture's folders written one way, so a golden holds
// the same bytes on every run and system: the state folder, the test's own, as
// /state, and both with '/' between a path's parts.
func scrubDirs(s string) string {
	if st := os.Getenv(folderVars().State); st != "" {
		s = scrubPath(s, st, "/state")
	}
	return scrubPath(s, filepath.FromSlash("/data"), "/data")
}

func bash(cmd string) string { return bashIn("/data/skein/acme/agents/builder-2", cmd) }

// bashIn is bash from a session in cwd.
func bashIn(cwd, cmd string) string {
	return `{"session_id":"s1","cwd":` + quote(cwd) + `,"hook_event_name":"PreToolUse","tool_name":"Bash","tool_use_id":"toolu_1","tool_input":{"command":` + quote(cmd) + `}}`
}

func quote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"', '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// The stores a hook entry reads or writes, and how each fails in
// TestEveryEntryFailsAsR9Says: the error a store's reader would give.
const (
	failSpool   = "spool unwritable"
	failProject = "project unreadable"
	failPhase   = "phase unreadable"
	failBinding = "binding unreadable"
	failStdin   = "stdin cut off"
)

// failures are the five, in the table's order.
var failures = []string{failSpool, failProject, failPhase, failBinding, failStdin}

// broken is x with what failed: its store's reader errs with why, or, for
// stdin, payload is cut off mid-object. It returns the payload to run.
func (x *fixture) broken(what, why, payload string) string {
	x.t.Helper()
	err := errors.New(why)
	switch what {
	case failSpool:
		x.d.Record = func(paths.Dirs, spec.SpoolEvent) error { return err }
	case failProject:
		x.loadErr = err
	case failPhase:
		x.phase.Body, x.phase.Err = nil, err
	case failBinding:
		x.d.Bound = func(paths.Dirs, string, string) (state.Binding, error) { return state.Binding{}, err }
	case failStdin:
		return payload[:len(payload)/2]
	default:
		x.t.Fatalf("no failure called %q", what)
	}
	return payload
}
