// Package enginetest runs a real skein-engine for a suite that drives the
// real skein: a tool call is refused with no Engine and the ledger is the
// Engine's, so a case that makes a call, stops an agent or reads what a
// command recorded needs one on its own state folder.
package enginetest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/go-socket/listen"
	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// Program is skein-engine as it is built, once for the process.
var Program = testkit.Build("cmd/skein-engine") //nolint:gochecknoglobals // one build per process

// Warm builds skein-engine, as Beside does on first use, and is its path,
// empty when the build failed, which Beside then names. A TestMain calls it
// before m.Run starts the tests' time limit.
func Warm() string { return Program.Path() }

// beside links skein-engine beside the skein at path, once for the process.
// A shard's child finds the link its sibling made.
var beside struct { //nolint:gochecknoglobals // one link per process, as the build is
	once sync.Once
	err  error
}

// Beside puts skein-engine beside the skein t's runs start, as a release
// lays the two out, and is its path. A hard link in testkit's own folder, as
// clitest's skein is, so its restore removes it too.
func Beside(t *testing.T) string {
	t.Helper()
	to := engine.Beside(clitest.Binary(t))
	beside.once.Do(func() {
		p := Program.Path()
		if p == "" {
			beside.err = errors.New(Program.Run().Stderr)
			return
		}
		if err := os.Link(p, to); !errors.Is(err, fs.ErrExist) {
			beside.err = err
		}
	})
	if beside.err != nil {
		t.Fatalf("could not put skein-engine beside skein: %v", beside.err)
	}
	return to
}

// Start gives env a state folder short enough for a socket's path, starts
// skein-engine on it in dir, and returns once it answers. The Engine is
// stopped by its saved id when t ends, or sooner by the stop returned. A system it can't start on, with no
// Unix socket or no cgo, skips the test. Call it before the case writes to
// its state folder: what env named before is not carried over.
func Start(t *testing.T, dir string, env map[string]string) (stop func()) {
	t.Helper()
	env["XDG_STATE_HOME"] = testkit.ShortDir(t)
	env["XDG_RUNTIME_DIR"] = testkit.ShortDir(t)
	if env["XDG_CONFIG_HOME"] == "" {
		env["XDG_CONFIG_HOME"] = testkit.ShortDir(t)
	}
	PageOfItsOwn(t.Context(), t, env)
	return Again(t, dir, env)
}

// Again starts skein-engine on env as Start left it, its state folder and
// its page's address kept, for a case that stopped the one Start gave it,
// and returns once it answers. It is stopped as Start's is.
func Again(t *testing.T, dir string, env map[string]string) (stop func()) {
	t.Helper()
	p := clitest.StartOther(t, Beside(t), dir, env)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	if err := client(env).Await(ctx, time.Now().Add(30*time.Second)); err != nil {
		out := p.Out()
		if strings.Contains(out, door.ErrNotHere.Error()) || strings.Contains(out, "built without cgo") {
			t.Skipf("skein-engine can't start on this system, and said why: %s", out)
		}
		t.Fatalf("skein-engine did not answer: %v\n%s", err, out)
	}
	return func() { p.Stop() }
}

// viewAddrLine is machine.toml's view_addr, where a test already set it.
var viewAddrLine = regexp.MustCompile(`(?m)^view_addr = "([^"]+)"$`)

// DiskOff is the line an acceptance case's machine.toml starts with: the
// disk guard's floor off, so a start never reads the free space of the
// machine the suite runs on, which its housekeeping moves. A dotted key, so
// what a case appends after it stays at the top level. A case that tests
// the floor sets [disk] itself.
const DiskOff = `disk.available = "0"`

// floorSet is a machine.toml that already sets the disk floor.
var floorSet = regexp.MustCompile(`(?m)^\s*(disk\.available\s*=|\[disk\])`)

// Machine is body as an acceptance case's machine.toml: DiskOff first.
func Machine(body string) []byte {
	return []byte(DiskOff + "\n" + body)
}

// PageOfItsOwn gives the Engine a test starts under env a loopback port
// of its own for Skein Web, machine.toml's view_addr, put first in the
// file so no table holds it, with DiskOff after it where the file sets no
// floor, and gives that address: the one already there where a test set
// it. Without it every Engine a test starts would serve the page on this
// machine's 127.0.0.1:7420, or wait on the view a person runs there.
func PageOfItsOwn(ctx context.Context, t *testing.T, env map[string]string) string {
	t.Helper()
	conf := env["XDG_CONFIG_HOME"]
	if conf == "" {
		t.Fatal("the test's environment names no XDG_CONFIG_HOME, where machine.toml gives Skein Web its port")
	}
	file := filepath.Join(conf, "skein", "machine.toml")
	was, err := os.ReadFile(file) //nolint:gosec // machine.toml in the test's own config folder
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	if m := viewAddrLine.FindSubmatch(was); m != nil {
		return string(m[1])
	}
	bind, cancel := context.WithTimeout(ctx, 2*time.Second) // Listen refuses a context with no deadline
	defer cancel()
	l, err := listen.Listen(bind, "127.0.0.1:0", listen.LoopbackOnly())
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	lines := []string{`view_addr = "` + addr + `"`}
	if !floorSet.Match(was) {
		lines = append(lines, DiskOff)
	}
	if err := os.WriteFile(file, []byte(strings.Join(append(lines, string(was)), "\n")), 0o600); err != nil { //nolint:gosec // the same file
		t.Fatal(err)
	}
	return addr
}

// Ledger is project's ledger on env's machine, a JSON line each, oldest
// first, as the Engine sends it: empty where nothing was recorded.
func Ledger(t *testing.T, env map[string]string, project string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	var b bytes.Buffer
	if err := client(env).Ledger(ctx, project, "", &b); err != nil {
		t.Fatalf("%s's ledger: %v", project, err)
	}
	return b.String()
}

// Inbox is the notes held for project's agent on env's machine, a JSON
// line each, in the order the inbox delivers them, as the Engine keeps
// them: empty where none is held.
func Inbox(t *testing.T, env map[string]string, project, agent string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	notes, err := client(env).HeldNotes(ctx, project, event.LocalMachine(), agent)
	if err != nil {
		t.Fatalf("%s's inbox in %s: %v", agent, project, err)
	}
	var b bytes.Buffer
	for _, n := range notes {
		line, err := json.Marshal(spec.NoteOf(n))
		if err != nil {
			t.Fatal(err)
		}
		b.Write(append(line, '\n'))
	}
	return b.String()
}

// Hold holds each of notes for project's agent on env's machine, in the
// order given, as a note sent and not yet taken: the case's own notes, put
// there before the command it runs.
func Hold(t *testing.T, env map[string]string, project, agent string, notes ...spec.HeldNote) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	for _, n := range notes {
		n.Project, n.Machine, n.Agent = project, event.LocalMachine(), agent
		if err := client(env).HoldNote(ctx, n); err != nil {
			t.Fatalf("hold %s for %s in %s: %v", n.ID, agent, project, err)
		}
	}
}

// Bind keeps b as its agent's binding in the Engine of env's state folder:
// the case's own, put there before the command it runs.
func Bind(t *testing.T, env map[string]string, b spec.Binding) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	if err := client(env).PutBinding(ctx, b); err != nil {
		t.Fatalf("bind %s in %s: %v", b.Agent, b.Project, err)
	}
}

// Bound is project's agent's binding as the Engine of env's state folder
// keeps it, and whether it has one.
func Bound(t *testing.T, env map[string]string, project, agent string) (spec.Binding, bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	b, err := client(env).Binding(ctx, project, agent)
	if errors.Is(err, spec.ErrNoBinding) {
		return spec.Binding{}, false
	}
	if err != nil {
		t.Fatalf("%s's binding in %s: %v", agent, project, err)
	}
	return b, true
}

// client is the Engine's client for env's state folder.
func client(env map[string]string) engineclient.Client {
	return engineclient.AtSocket(filepath.Join(env["XDG_STATE_HOME"], "skein"))
}

// quietFor is how long the machine's database must go unwritten before a
// case may take it as settled: past the 10 s a skein process holds its
// recorded events before it sends them (spool's batchAge), so the Engine's
// worker's first round, which up --apply started, has landed.
const quietFor = 11 * time.Second

// Settled returns once the Engine on env has written nothing to the
// machine's database for quietFor, so a case that holds a dry run to writing
// nothing (R1) reads what the run wrote, not the worker's late events. It
// fails t where the Engine is still writing after a minute.
func Settled(t *testing.T, env map[string]string) {
	t.Helper()
	wal := filepath.Join(env["XDG_STATE_HOME"], "skein", "_machine", "machine.duckdb.wal")
	mark := func() string {
		info, err := os.Stat(wal)
		if err != nil {
			return "none"
		}
		return info.ModTime().String() + " " + strconv.FormatInt(info.Size(), 10)
	}
	end := time.Now().Add(time.Minute)
	last, since := mark(), time.Now()
	for time.Since(since) < quietFor {
		if time.Now().After(end) {
			t.Fatalf("the Engine still writes %s a minute on", wal)
		}
		time.Sleep(200 * time.Millisecond)
		if now := mark(); now != last {
			last, since = now, time.Now()
		}
	}
}

// Register keeps file as project name's roster in the registry of the Engine
// of env's state folder: the case's own registration, put there before the
// command it runs.
func Register(t *testing.T, env map[string]string, name, file string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	if r, err := filepath.EvalSymlinks(file); err == nil {
		file = r // as the registry holds it, its links followed: a Mac's /tmp reads as /private/tmp
	}
	e := spec.ProjectEntry{Name: name, File: file, Registered: time.Now().UTC()}
	if err := client(env).PutProject(ctx, e); err != nil {
		t.Fatalf("register %s: %v", name, err)
	}
}

// Registered is the projects the Engine of env's state folder keeps.
func Registered(t *testing.T, env map[string]string) []spec.ProjectEntry {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	es, err := client(env).Projects(ctx)
	if err != nil {
		t.Fatalf("the registry: %v", err)
	}
	return es
}
