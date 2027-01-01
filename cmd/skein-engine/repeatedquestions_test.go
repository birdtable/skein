//go:build cgo

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/go-files/fileprint"
	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/database/answer"
	"github.com/birdtable/skein/internal/database/store"
	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/engine/host/process"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// recordingEngine is the first argument of runRecording's child.
const recordingEngine = "recording-engine"

// A said is one thing the recording Engine did: a message to a database, with
// the database and its arguments, or a config file read.
type said struct {
	Database string            `json:"database,omitempty"`
	Name     string            `json:"name,omitempty"`
	Args     []json.RawMessage `json:"args,omitempty"`
	Read     string            `json:"read,omitempty"`
}

// A recorder appends what is said to a file, a line each.
type recorder struct {
	mu sync.Mutex
	to io.Writer
}

func (r *recorder) say(s said) {
	r.mu.Lock()
	defer r.mu.Unlock()
	// a line that is not written is one the parent does not find
	_ = json.NewEncoder(r.to).Encode(s) //nolint:forbidigo // what the parent reads, no command's output
}

// recordedFiles records each config file read through it.
type recordedFiles struct {
	spec.ConfigFiles
	r *recorder
}

func (f recordedFiles) Read(path string, limit int64) ([]byte, error) {
	b, err := f.ConfigFiles.Read(path, limit)
	if err == nil {
		f.r.say(said{Read: path})
	}
	return b, err
}

func (f recordedFiles) ForOneLoad() spec.ConfigFiles {
	return recordedFiles{f.ConfigFiles.ForOneLoad(), f.r}
}

// recordedDatabases are the Engine's databases in its own process, each a
// client of a store of this process with every message recorded: no
// skein-database runs, so nothing comes by its stream.
type recordedDatabases struct {
	ctx context.Context //nolint:containedctx // the Engine's run
	d   paths.Dirs
	r   *recorder
	say func(string, ...any)

	mu   sync.Mutex
	open map[string]*database
}

func (b *recordedDatabases) database(ctx context.Context, fleet string) (*database, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	name := spec.DatabaseNameOf(fleet)
	if db, ok := b.open[name]; ok {
		return db, nil
	}
	var w *store.Writer
	var err error
	if fleet == "" {
		w, err = store.OpenMachineWriter(ctx, b.d)
	} else {
		w, err = store.OpenFleetWriter(ctx, b.d, fleet)
	}
	if err != nil {
		return nil, err
	}
	send := func(ctx context.Context, m spec.DatabaseMessage) (spec.DatabaseAnswer, error) {
		b.r.say(said{Database: name, Name: m.Name, Args: m.Args})
		return answer.Message(context.WithoutCancel(ctx), w, m), nil
	}
	db := newDatabase(b.ctx, wiring{name: name, state: b.d.State, say: b.say, write: send, read: send, letGo: func() {}}) //nolint:contextcheck // the Engine's run, which the database's life is
	b.open[name] = db
	return db, nil
}

func (b *recordedDatabases) Machine(ctx context.Context) (process.MachineDatabase, error) {
	db, err := b.database(ctx, "")
	if err != nil {
		return nil, err
	}
	return holdsProjects(b.d.State, db), nil
}

func (b *recordedDatabases) Fleet(ctx context.Context, name string) (process.FleetDatabase, error) {
	db, err := b.database(ctx, name)
	if err != nil {
		return nil, err
	}
	return db.asFleet(), nil
}

func (b *recordedDatabases) Has(string) (bool, error) { return true, nil }

// noUpkeep is an upkeep with nothing due.
type noUpkeep struct{ process.Upkeep }

func (noUpkeep) Settled(context.Context, []string) error { return nil }
func (noUpkeep) Backup(context.Context, spec.HeldDatabases, string, int) []spec.DatabaseBackup {
	return nil
}
func (noUpkeep) Last(spec.HeldDatabases, string) []spec.DatabaseBackup                { return nil }
func (noUpkeep) Footprints(context.Context, spec.HeldDatabases) []spec.EngineDatabase { return nil }

// runRecording is the recordingEngine child: skein-engine with its fleets'
// loops, over databases that record to record, in the environment env's file
// holds. It runs until the test is ended.
func runRecording(t *testing.T, env, record string) {
	t.Helper()
	b, err := os.ReadFile(env)
	if err != nil {
		t.Fatal(err)
	}
	for p := range strings.SplitSeq(string(b), "\n") {
		k, v, _ := strings.Cut(p, "=")
		// this process is the child, its one test's own, which is parallel
		if err := os.Setenv(k, v); err != nil { //nolint:usetesting // t.Setenv refuses a parallel test
			t.Fatal(err)
		}
	}
	out, err := os.OpenFile(record, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	r := &recorder{to: out}
	go stacksOn(t.Context(), record)
	loops := func(w loopsWiring) fleetLoop {
		made := skeinsLoop(w)
		files, err := spec.WiredConfigFiles()
		if err != nil {
			t.Fatal(err)
		}
		spec.RegisterConfigFiles(recordedFiles{files, r})
		return made
	}
	on := func(ctx context.Context, d paths.Dirs, _ string, say func(string, ...any)) held {
		dbs := &recordedDatabases{ctx: ctx, d: d, r: r, say: say, open: map[string]*database{}}
		return held{
			databases: dbs, upkeep: noUpkeep{}, end: func() {},
			moves: func(ctx context.Context, _ func() []string, _ func(spec.Moved)) error { <-ctx.Done(); return nil },
		}
	}
	if code := runOn(t.Context(), nil, os.Getenv, t.Output(), loops, on); code != 0 {
		t.Errorf("the Engine ended %d", code)
	}
}

// movingWrites is whether the write named write may move what the read named
// read answers, as the Engine drops what it holds (movedBy). A read with no
// table here is moved by no write: asked twice, it is repeated.
func movingWrites(read, write string) bool {
	table, ok := readTables[read]
	if !ok {
		return false
	}
	moved, known := movedBy[write]
	if !known {
		moved, known = machineMovedBy[write]
	}
	return !known || slices.Contains(moved, table)
}

// readTables are the tables the held reads answer from.
var readTables = func() map[string]string { //nolint:gochecknoglobals // a table, read only
	m := map[string]string{
		"Projects": projectsHeld, "FleetList": fleetsHeld, "RoomHeld": roomHeld, "UpkeepSettings": settingsHeld,
		"LedgerAfter": spec.MovedLedger, "LastHooks": spec.MovedEvents, "EventsAfter": spec.MovedEvents, "JobRuns": runsHeld,
	}
	for table, read := range heldLists() {
		m[read] = table
	}
	return m
}()

// busyRounds is how many rounds of the fleet are judged, work going on, after
// the Engine's first: in that one each of its readers reads the roster and
// machine.toml for itself, and an empty ledger is read whole more than once.
const busyRounds = 4

// recorded reads what the recording Engine said so far; a line not yet whole is
// left for the next read.
func recorded(t *testing.T, file string) []said {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	var out []said
	for line := range bytes.Lines(b) {
		var s said
		if !bytes.HasSuffix(line, []byte("\n")) {
			break
		}
		if err := json.Unmarshal(line, &s); err != nil {
			t.Fatalf("a recorded line: %v: %s", err, line)
		}
		out = append(out, s)
	}
	return out
}

// recordingFleet is quietFleet's fleet, its Engine a child of this test that
// records, and the file it records to.
func recordingFleet(t *testing.T, n int) (context.Context, engineclient.Client, string, *watched) {
	t.Helper()
	home := testkit.ShortDir(t)
	placed := placedPairs(t, home)
	enginetest.MachineOfItsOwn(t, map[string]string{clitest.VarConfig: filepath.Dir(foldersIn(t, envIn(t, home)).Config)})
	conf := filepath.Join(foldersIn(t, envIn(t, home)).Config, "machine.toml")
	was, err := os.ReadFile(conf)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(conf, append(was, "\n[engine]\nsafety_round = \"10s\"\n"...), 0o600); err != nil {
		t.Fatal(err)
	}
	pid := agentsRun(t)
	start, err := proc.Start(pid)
	if err != nil {
		t.Fatal(err)
	}
	roster := strings.Replace(noAgents(home), "cap = 1", "cap = "+strconv.Itoa(n+1), 1)
	var agents []string
	for i := range n {
		agent := fmt.Sprintf("builder-%d", i+1)
		agents = append(agents, agent)
		roster += agent + " = { kind = \"lead\", repo = \"me/acme\" }\n"
		pane := filepath.Join(home, "faketmux", "sessions", "acme_"+agent)
		if err := os.MkdirAll(pane, 0o700); err != nil {
			t.Fatal(err)
		}
		for name, body := range map[string]string{"env": "", "dir": home + "\n", "argv": "claude\n", "pid": strconv.Itoa(pid) + "\n", "opt@skein-project": "acme", "opt@skein-agent": agent} {
			if err := os.WriteFile(filepath.Join(pane, name), []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	// a folder of the roster's own: what the run writes in home moves no
	// folder a load looked in
	file := filepath.Join(home, "project", "skein.toml")
	if err := os.Mkdir(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(roster), 0o600); err != nil {
		t.Fatal(err)
	}
	pairs := append(placed, "SKEIN_GH=/nonexistent/gh", "SKEIN_CSWAP_DIR="+filepath.Join(home, "no-switcher"))
	env, record := filepath.Join(home, "env"), filepath.Join(home, "said.jsonl")
	if err := os.WriteFile(env, []byte(strings.Join(pairs, "\n")), 0o600); err != nil {
		t.Fatal(err)
	}
	// a file changed within fileprint.Settle of its read is read again the
	// next time: these have stood that long when the Engine first reads them
	<-time.After(fileprint.Settle + 500*time.Millisecond)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	ended := make(chan string, 1)
	go func() {
		code, out, err := testkit.Rerun(ctx, 1<<22, recordingEngine, env, record)
		ended <- fmt.Sprintf("code %d, %v:\n%s", code, err, out)
	}()
	t.Cleanup(func() { cancel(); <-ended })
	state := stateIn(t, home)
	client := engineclient.AtSocket(state)
	var addr []byte
	for addr == nil || client.Up(ctx) != nil {
		select {
		case how := <-ended:
			ended <- how
			t.Fatalf("the recording Engine ended before it listened: %s", how)
		case <-ctx.Done():
			t.Fatalf("the recording Engine did not listen: %v", ctx.Err())
		case <-time.After(100 * time.Millisecond):
		}
		addr, _ = os.ReadFile(door.RecordFile(state)) // nil while it is not there
	}
	if code := ownAcme(t, strings.TrimSpace(string(addr)), file); code != http.StatusOK {
		t.Fatalf("own acme: %d", code)
	}
	for i, agent := range agents {
		if err := client.PutBinding(ctx, spec.Binding{Schema: 2, Project: "acme", Agent: agent, SessionID: fmt.Sprintf("11111111-1111-4111-8111-%012d", i),
			PID: &pid, PIDStart: start, Source: "startup", At: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	w := watchOn(t, state, stacksFrom(record))
	return ctx, client, record, w
}

// repeated is each question asked twice with no write between that may have
// moved its answer, and each config file read twice, by what was said.
func repeated(all []said) (questions, files []string) {
	asked := map[string]int{} // each question, by where it was last asked
	read := map[string]int{}
	for i, s := range all {
		switch {
		case s.Read != "":
			if read[s.Read]++; read[s.Read] == 2 {
				files = append(files, s.Read)
			}
		case !slices.Contains(spec.DatabaseWrites(), s.Name):
			key := s.Database + " " + s.Name
			for _, a := range s.Args {
				key += " " + string(a)
			}
			if last, ok := asked[key]; ok && !slices.ContainsFunc(all[last+1:i], func(w said) bool {
				return w.Database == s.Database && slices.Contains(spec.DatabaseWrites(), w.Name) && movingWrites(s.Name, w.Name)
			}) {
				questions = append(questions, key)
			}
			asked[key] = i
		}
	}
	return questions, files
}

// Over several rounds with its agents at work, the Engine asks its databases no
// question with the same arguments twice unless something was written that may
// have moved the answer, and reads no config file twice, none of them edited.
// The account's group is not judged: go-files looks it up once a load, on
// Linux alone, so that a group that changed is seen by the next.
//
// What it costs when this fails: a busy fleet has skein-database answer again
// what the Engine was just told, and the machine's files are read every round,
// so skein takes CPU from the agents in the measure they work.
func TestABusyFleetAsksNoQuestionTwiceWithNothingMovedBetween(t *testing.T) {
	t.Parallel()
	ctx, client, record, w := recordingFleet(t, 3)
	rounds := func(all []said) (n int) {
		for _, s := range all {
			if s.Name == sealLine {
				n++
			}
		}
		return n
	}
	var all []said
	from := 0 // where the first round ended, 0 while it runs
	for i := 0; from == 0 || rounds(all[from:]) < busyRounds; i++ {
		agent := fmt.Sprintf("builder-%d", i%3+1)
		if err := client.PutEvent(ctx, spec.SpoolEvent{ID: "work-" + strconv.Itoa(i), TS: time.Now(), Project: "acme", Machine: "box", Agent: agent,
			Session: fmt.Sprintf("11111111-1111-4111-8111-%012d", i%3), Kind: "claude.PreToolUse", Src: "hook"}, nil); err != nil {
			t.Fatal(err)
		}
		select {
		case <-ctx.Done():
			t.Fatalf("no %d rounds after the first: %v", busyRounds, ctx.Err())
		case <-time.After(2 * time.Second):
		}
		if from == 0 {
			// a round is in the Engine's own run once it ended
			own, err := w.ownRun(ctx, client)
			if err != nil {
				t.Fatal(err)
			}
			for _, p := range own.Processes {
				if len(p.Rounds) > 0 {
					from = len(recorded(t, record))
				}
			}
		}
		all = recorded(t, record)
	}
	questions, files := repeated(all[from:])
	for _, q := range questions {
		t.Errorf("asked again with nothing moved: %s", q)
	}
	for _, f := range files {
		t.Errorf("a config file read again with nothing changed: %s", f)
	}
}
