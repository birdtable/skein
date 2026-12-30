//go:build cgo

package store

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	osexec "os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/birdtable/go-files/trust"
	"github.com/birdtable/go-socket/dial"
	golisten "github.com/birdtable/go-socket/listen"
	"github.com/birdtable/go-socket/peer"

	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A throwaway measurement, never to be merged: what a program of its own
// that opens the database costs the program that asks it. The second
// program is this test binary, run again in a role.

const measureEnv = "MEASURE_"

// measured is the environment as the binary was started, read before the
// test kit clears it.
var measured = map[string]string{}

func measureRole() bool {
	for _, kv := range os.Environ() {
		if k, v, ok := strings.Cut(kv, "="); ok && strings.HasPrefix(k, measureEnv) {
			measured[strings.TrimPrefix(k, measureEnv)] = v
		}
	}
	switch measured["ROLE"] {
	case "serve":
		if err := measureServe(); err != nil {
			fmt.Fprintln(os.Stderr, "serve:", err)
			os.Exit(3)
		}
		return true
	case "spin":
		go func() {
			for x := uint64(1); ; x = x*6364136223846793005 + 1 {
				spun.Store(x)
			}
		}()
		_, _ = io.Copy(io.Discard, os.Stdin)
		return true
	}
	return false
}

var spun atomic.Uint64

type measureReply struct {
	Took   time.Duration
	Main   time.Time
	Open   time.Duration
	Listen time.Duration
	Phases [4]time.Duration // the machine's connect and steps, the fleet's connect and steps
	N      int
	Mem    int64
	Err    string
}

func measureShare(d paths.Dirs) (spec.DatabaseShare, error) {
	p, err := d.FleetDatabase("acme")
	if err != nil {
		return spec.DatabaseShare{}, err
	}
	n, err := FileSize(p)
	return spec.FleetShare().Fit(n), err
}

// measureServe is the second program: it opens the machine's database and
// the fleet's as skein-engine does, unless STORE is no, then listens as its
// door does, and ends when its stdin closes.
func measureServe() error {
	main := time.Now()
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	go func() { _, _ = io.Copy(io.Discard, os.Stdin); stop() }()
	d := paths.Dirs{State: measured["STATE"]}
	var w, m *Writer
	var phases [4]time.Duration
	if measured["STORE"] != "no" {
		share, err := measureShare(d)
		if err != nil {
			return err
		}
		mp, err := d.MachineDatabase()
		if err != nil {
			return err
		}
		if m, err = measureOpen(ctx, mp, spec.MachineShare(), machineScope, phases[:2]); err != nil {
			return err
		}
		defer func() { _ = m.Close() }()
		fp, err := d.FleetDatabase("acme")
		if err != nil {
			return err
		}
		if w, err = measureOpen(ctx, fp, share, fleetScope, phases[2:]); err != nil {
			return err
		}
		defer func() { _ = w.Close() }()
	}
	opened := time.Now()
	me, err := trust.Account()
	if err != nil {
		return err
	}
	root, err := trust.MkdirPrivate(measured["SOCKET"], trust.Who{})
	if err != nil {
		return err
	}
	_ = root.Close()
	addr, err := golisten.Local(measured["SOCKET"], "database")
	if err != nil {
		return err
	}
	var opts []golisten.ListenOption
	if !golisten.IsPipe(addr) {
		opts = append(opts, golisten.SocketMode(0o600), golisten.ReplaceEvenIfBusy())
	}
	setup, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	l, err := golisten.Listen(setup, addr, opts...)
	if err != nil {
		return err
	}
	l.Listener = peer.Listener(l.Listener, peer.Principals(me), nil)
	up := measureReply{Main: main, Open: opened.Sub(main), Listen: time.Since(opened), Phases: phases}
	h := http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		var q measureAsk
		out := up
		if err := json.NewDecoder(r.Body).Decode(&q); err != nil {
			out.Err = err.Error()
		} else {
			start := time.Now()
			out.N, err = measureDo(r.Context(), w, m, q)
			out.Took = time.Since(start)
			if err != nil {
				out.Err = err.Error()
			}
		}
		if err := json.NewEncoder(rw).Encode(out); err != nil {
			fmt.Fprintln(os.Stderr, "answer:", err)
		}
	})
	return golisten.Serve(ctx, []*golisten.Listener{l}, golisten.Same(h), golisten.Options{Grace: 5 * time.Second, ReadHeaderTimeout: 10 * time.Second, KeepAlive: time.Minute})
}

// measureOpen is OpenFleetWriterOn or OpenMachineWriterOn in its two parts,
// each timed: the first connection, and the steps to the record's version.
func measureOpen(ctx context.Context, path string, share spec.DatabaseShare, sc scope, took []time.Duration) (*Writer, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	from := time.Now()
	db, hot, err := connectHot(ctx, path, share)
	if err != nil {
		return nil, err
	}
	if err := db.PingContext(ctx); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	took[0], from = time.Since(from), time.Now()
	if err := makeLive(ctx, db, sc); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	took[1] = time.Since(from)
	return start(ctx, &Store{db: db, hot: hot}), nil
}

type measureAsk struct {
	Do     string
	I      int
	Key    string
	At     time.Time
	Folder string
}

// measureDo is one call to the store, the ones a guard's decision makes and
// the two long ones.
func measureDo(ctx context.Context, w, m *Writer, q measureAsk) (int, error) {
	agent := fmt.Sprintf("builder-%d", q.I%measureAgents)
	id := fmt.Sprintf("%s-%d", q.Key, q.I)
	switch q.Do {
	case "ping":
		return 0, nil
	case "binding":
		b, err := w.Binding(ctx, "acme", agent)
		return b.Step, err
	case "holds":
		h, err := w.Holds(ctx, "acme")
		return len(h), err
	case "send":
		return m.CountSend(ctx, spec.SendCount{Project: "acme", Agent: agent, To: "hub", At: q.At, Window: 30 * time.Minute, Limit: 30})
	case "decision":
		return 0, w.PutDecision(ctx, spec.Decision{ID: id, Project: "acme", Machine: "box", Agent: agent, Run: "run-" + agent,
			Rule: "guard.push", Hook: "PreToolUse", Outcome: spec.DecisionAllow, Asked: q.At, Decided: q.At})
	case "event":
		return 0, w.PutEvent(ctx, spec.SpoolEvent{V: 1, ID: id, TS: q.At, Project: "acme", Machine: "box", Agent: agent,
			Session: "s1", RunID: "run-" + agent, Cwd: "/work", Kind: "tool_call", Src: "hook", Native: "PreToolUse",
			Data: map[string]any{"tool_name": "Bash", "command": strings.Repeat("go test ./... ", 20)}}, nil)
	case "usage":
		u, err := w.Usage(ctx, spec.UsageAsk{Project: "acme", Day: q.At.Add(-24 * time.Hour), Week: q.At.Add(-7 * 24 * time.Hour), To: q.At})
		return len(u.Agents), err
	case "backup":
		_, err := BackupInto(ctx, w, q.Folder, "fleet-acme", q.At, 2)
		return 0, err
	}
	return 0, errors.New("no such call: " + q.Do)
}

const measureAgents = 120

func number(t *testing.T, name string, unset int) int {
	t.Helper()
	n, err := strconv.Atoi(cmp.Or(measured[name], strconv.Itoa(unset)))
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// measureSeed is a fleet of 120 agents: sessions of 1500 model calls and
// tool calls each over 28 days, an event a tool call, and the ledger.
func measureSeed(t *testing.T, d paths.Dirs, sessions int, now time.Time) {
	t.Helper()
	ctx := t.Context()
	w, err := OpenFleetWriter(ctx, d, "acme")
	if err != nil {
		t.Fatal(err)
	}
	for i := range measureAgents {
		pid := 1000 + i
		if err := w.PutBinding(ctx, spec.Binding{Project: "acme", Agent: fmt.Sprintf("builder-%d", i), SessionID: fmt.Sprintf("s%d", i),
			Transcript: "/work/acme/s.jsonl", Cwd: "/work/acme", PID: &pid, PIDStart: "1", Source: "startup",
			RunID: fmt.Sprintf("run-builder-%d", i), At: now}); err != nil {
			t.Fatal(err)
		}
	}
	var holds []spec.StopHold
	for i := range 10 {
		holds = append(holds, spec.StopHold{Project: "acme", Agent: fmt.Sprintf("builder-%d", i), By: "hub", Reason: "asleep", At: now})
	}
	if err := w.PutHolds(ctx, holds, false); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	p, err := d.FleetDatabase("acme")
	if err != nil {
		t.Fatal(err)
	}
	// The rows go in whole, past the bound the measured program keeps.
	db, _, err := connectHot(ctx, p, spec.DatabaseShare{Threads: 3, Memory: 3 << 30})
	if err != nil {
		t.Fatal(err)
	}
	first := now.Add(-28 * 24 * time.Hour).UTC()
	apart := int64(28 * 24 * 60 * 60 / sessions)
	for _, q := range []struct {
		text string
		args []any
	}{
		{`INSERT INTO sessions (id, machine, kind, project, agent, started_at, ended_at, source_id)
		  SELECT 's' || i, 'box', 'main', 'acme', 'builder-' || (i % 120), ?::TIMESTAMPTZ + i * ? * INTERVAL 1 SECOND,
		         ?::TIMESTAMPTZ + i * ? * INTERVAL 1 SECOND + INTERVAL 3 HOUR, 1 FROM range(?) r(i)`, []any{first, apart, first, apart, sessions}},
		{`INSERT INTO api_calls (id, session_id, seq, "at", model, tokens_in, tokens_out, cache_read, cache_write, machine, source_id, at_offset)
		  SELECT 'msg_' || md5(i || '-' || j), 's' || i, j, ?::TIMESTAMPTZ + i * ? * INTERVAL 1 SECOND + j * INTERVAL 7 SECOND,
		         'opus', 10, 20, 30, 5, 'box', 1, i * 1500 + j FROM range(?) r(i), range(1500) q(j)`, []any{first, apart, sessions}},
		{`INSERT INTO tool_calls (id, api_call_id, session_id, "at", tool, target, result_bytes, source_id, at_offset)
		  SELECT 'toolu_' || substr(id, 5), id, session_id, "at", 'Bash', 'go test ./internal/' || at_offset, 100, 2, at_offset FROM api_calls`, nil},
		{`INSERT INTO events (id, "at", session_id, run_id, project, agent, kind, native, src, fields, machine, cwd, runtime)
		  SELECT md5('e' || a.id), a."at", a.session_id, 'run-' || s.agent, 'acme', s.agent, 'tool_call', 'PreToolUse', 'hook',
		         '{"tool_name":"Bash","command":"go test ./internal/' || a.at_offset || '","id":"' || md5(a.id) || '"}', 'box', '/work/acme', 'claude'
		    FROM api_calls a JOIN sessions s ON s.id = a.session_id WHERE a.seq % 2 = 0`, nil},
		{`INSERT INTO ledger (machine, seq, "at", project, agent, action, reason, payload_digest, prev_hash, hash)
		  SELECT 'box', i + 1, ?::TIMESTAMPTZ + i * INTERVAL 10 SECOND, 'acme', 'builder-' || (i % 120), 'decision', 'allow ' || md5('' || i),
		         unhex(sha256('p' || i)), unhex(sha256('h' || (i - 1))), unhex(sha256('h' || i)) FROM range(?) r(i)`, []any{first, sessions * 200}},
		{`INSERT INTO decisions (id, kind, "by", rule_key, hook_name, outcome, asked_at, decided_at, source_id)
		  SELECT md5('d' || i), 'guard', 'skein', 'guard.push', 'PreToolUse', 'allow', ?::TIMESTAMPTZ + i * INTERVAL 10 SECOND, ?::TIMESTAMPTZ + i * INTERVAL 10 SECOND, 1
		    FROM range(?) r(i)`, []any{first, first, sessions * 200}},
		{`INSERT INTO now_work (session_id, project, agent, from_at, to_at, ticket, source_id, at_offset)
		  SELECT id, project, agent, started_at, ended_at, 'item-' || substr(id, 2), 3, 0 FROM sessions`, nil},
		{`INSERT INTO outcomes (ticket, "at", kind, machine, source_id, at_offset)
		  SELECT 'item-' || i, ?::TIMESTAMPTZ, 'merged', 'box', 4, i FROM range(?) r(i)`, []any{now, sessions * 9 / 10}},
		{`CHECKPOINT`, nil},
	} {
		if _, err := db.ExecContext(ctx, q.text, q.args...); err != nil {
			t.Fatalf("seed: %v\n%.90s", err, q.text)
		}
	}
	if err := closeOnce(db); err != nil {
		t.Fatal(err)
	}
}

type measureChild struct {
	cmd    *osexec.Cmd
	in     io.WriteCloser
	client *http.Client
	since  time.Time
}

func (c *measureChild) end(t *testing.T) {
	t.Helper()
	_ = c.in.Close()
	if err := c.cmd.Wait(); err != nil {
		t.Logf("the program's end: %v", err)
	}
}

func measureStart(t *testing.T, role, state, socket, storeIs string) *measureChild {
	t.Helper()
	cmd := osexec.Command(os.Args[0]) //nolint:gosec // this test binary
	cmd.Env = append(os.Environ(), measureEnv+"ROLE="+role, measureEnv+"STATE="+state, measureEnv+"SOCKET="+socket, measureEnv+"STORE="+storeIs)
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	c := &measureChild{cmd: cmd, in: in, since: time.Now()}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = in.Close(); _ = cmd.Process.Kill() })
	if role == "serve" {
		addr, err := golisten.Local(socket, "database")
		if err != nil {
			t.Fatal(err)
		}
		if c.client, err = dial.Client(addr); err != nil {
			t.Fatal(err)
		}
	}
	return c
}

func (c *measureChild) ask(ctx context.Context, q measureAsk) (measureReply, error) {
	b, err := json.Marshal(q)
	if err != nil {
		return measureReply{}, err
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://local/", strings.NewReader(string(b)))
	if err != nil {
		return measureReply{}, err
	}
	res, err := c.client.Do(r)
	if err != nil {
		return measureReply{}, err
	}
	defer func() { _, _ = io.Copy(io.Discard, res.Body); _ = res.Body.Close() }()
	var out measureReply
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		return out, err
	}
	if out.Err != "" {
		return out, errors.New(out.Err)
	}
	return out, nil
}

// first asks until the first answer: the start as a caller waits for it.
func (c *measureChild) first(t *testing.T, do string) (measureReply, time.Duration) {
	t.Helper()
	var last error
	for time.Since(c.since) < 30*time.Second {
		r, err := c.ask(t.Context(), measureAsk{Do: do, At: time.Now()})
		if err == nil {
			return r, time.Since(c.since)
		}
		if r.Err != "" {
			t.Fatal(err)
		}
		last = err
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("the program never answered: %v", last)
	return measureReply{}, 0
}

func ms(d time.Duration) string { return fmt.Sprintf("%.2f", float64(d)/1e6) }

func spread(ds []time.Duration) string {
	if len(ds) == 0 {
		return "none"
	}
	s := slices.Sorted(slices.Values(ds))
	return fmt.Sprintf("n=%d median=%s p99=%s longest=%s ms", len(s), ms(s[len(s)/2]), ms(s[len(s)*99/100]), ms(s[len(s)-1]))
}

// say prints a row now, so a run that is cut still says what it read.
func say(format string, a ...any) { fmt.Fprintf(os.Stderr, "MEASURE "+format+"\n", a...) }

func measureCopy(t *testing.T, from, to string) {
	t.Helper()
	if err := os.RemoveAll(to); err != nil {
		t.Fatal(err)
	}
	if err := os.CopyFS(to, os.DirFS(from)); err != nil {
		t.Fatal(err)
	}
}

func measureSizes(t *testing.T, state string) string {
	t.Helper()
	p, err := paths.Dirs{State: state}.FleetDatabase("acme")
	if err != nil {
		t.Fatal(err)
	}
	file, wal, err := FileSizes(p)
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("file=%.1fMB wal=%.1fMB", float64(file)/1e6, float64(wal)/1e6)
}

// measureStarts starts the program n times over state and says how long the
// first answer took; cold drops the system's file cache first.
func measureStarts(t *testing.T, name, state, socket, storeIs string, n int, cold, fresh bool) {
	t.Helper()
	var total, process, opened, listening, ask, cpu []time.Duration
	var phases [4][]time.Duration
	do := "binding"
	if storeIs == "no" {
		do = "ping"
	}
	for i := range n {
		use := state
		if fresh { // each start replays the log a kill left, so each has its own copy
			use = state + "-" + strconv.Itoa(i)
			measureCopy(t, state, use)
		}
		if cold {
			files := []string{os.Args[0]}
			_ = filepath.WalkDir(use, func(p string, e os.DirEntry, err error) error {
				if err == nil && !e.IsDir() {
					files = append(files, p)
				}
				return nil
			})
			c := osexec.Command("bash", append([]string{"-c", measured["COLD"], "cold"}, files...)...) //nolint:gosec // the workflow's own line
			if out, err := c.CombinedOutput(); err != nil {
				say("%s: not measured, the file cache was not dropped: %v %s", name, err, out)
				return
			}
		}
		c := measureStart(t, "serve", use, socket, storeIs)
		r, took := c.first(t, do)
		total, process, opened = append(total, took), append(process, r.Main.Sub(c.since)), append(opened, r.Open)
		listening, ask = append(listening, r.Listen), append(ask, r.Took)
		for k, p := range r.Phases {
			phases[k] = append(phases[k], p)
		}
		c.end(t)
		cpu = append(cpu, c.cmd.ProcessState.UserTime()+c.cmd.ProcessState.SystemTime())
		if fresh {
			_ = os.RemoveAll(use)
		}
	}
	say("start %s: %s | to main %s | open %s | listen %s | first question %s", name, spread(total), spread(process), spread(opened), spread(listening), spread(ask))
	say("opening %s: machine connect %s | machine steps %s | fleet connect %s | fleet steps %s | cpu of the whole run, its close too %s", name,
		spread(phases[0]), spread(phases[1]), spread(phases[2]), spread(phases[3]), spread(cpu))
	say("in order %s: open %s | cpu %s", name, measureInOrder(opened), measureInOrder(cpu))
}

func measureInOrder(ds []time.Duration) string {
	var out []string
	for _, d := range ds {
		out = append(out, strconv.FormatInt(d.Milliseconds(), 10))
	}
	return strings.Join(out, " ")
}

// measureGrow writes events from 32 callers until the fleet's log holds
// size bytes, or most has passed.
func measureGrow(t *testing.T, c *measureChild, state, key string, size int64, most time.Duration) {
	t.Helper()
	p, err := paths.Dirs{State: state}.FleetDatabase("acme")
	if err != nil {
		t.Fatal(err)
	}
	by := time.Now().Add(most)
	var full atomic.Bool
	var wg sync.WaitGroup
	for k := range 32 {
		wg.Go(func() {
			for i := 0; !full.Load() && time.Now().Before(by); i++ {
				if _, err := c.ask(t.Context(), measureAsk{Do: "event", I: i, Key: fmt.Sprintf("%s-%d", key, k), At: time.Now()}); err != nil {
					t.Errorf("grow the log: %v", err)
					return
				}
				if _, wal, err := FileSizes(p); err == nil && wal >= size {
					full.Store(true)
				}
			}
		})
	}
	wg.Wait()
}

// calls makes n of do one after another, or as many as fit in most, and
// says the whole wait and the store's own part.
func calls(ctx context.Context, n int, most time.Duration, do func(i int) (time.Duration, error)) (whole, own []time.Duration, err error) {
	by := time.Now().Add(most)
	for i := 0; i < n && time.Now().Before(by); i++ {
		start := time.Now()
		o, err := do(i)
		if err != nil {
			return whole, own, err
		}
		whole, own = append(whole, time.Since(start)), append(own, o)
		if ctx.Err() != nil {
			return whole, own, ctx.Err()
		}
	}
	return whole, own, nil
}

func measureSpin(t *testing.T) (stop func()) {
	t.Helper()
	if measured["SPIN"] == "no" {
		say("no load put on this machine: the next busy rows are quiet ones")
		return func() {}
	}
	var all []*measureChild
	for range runtime.NumCPU() {
		all = append(all, measureStart(t, "spin", "", "", ""))
	}
	time.Sleep(time.Second)
	return func() {
		for _, c := range all {
			c.end(t)
		}
	}
}

var decisionCalls = []string{"ping", "binding", "holds", "send", "decision", "event"}

func measureCalls(t *testing.T, name string, n int, ask func(measureAsk) (time.Duration, error)) {
	t.Helper()
	for _, do := range decisionCalls {
		whole, own, err := calls(t.Context(), n, 15*time.Second, func(i int) (time.Duration, error) {
			return ask(measureAsk{Do: do, I: i, Key: name, At: time.Now()})
		})
		if err != nil {
			t.Fatalf("%s %s: %v", name, do, err)
		}
		say("call %s %s: %s | the store's own part %s", name, do, spread(whole), spread(own))
	}
}

// measureBeside is guard writes from four callers, beside a usage question
// asked again and again and one backup after another.
func measureBeside(t *testing.T, name string, c *measureChild, folder string, length time.Duration, long bool) {
	t.Helper()
	ctx, stop := context.WithTimeout(t.Context(), length)
	defer stop()
	var mu sync.Mutex
	got := map[string][]time.Duration{}
	var wg sync.WaitGroup
	loop := func(do, key string, rest time.Duration) {
		wg.Go(func() {
			for i := 0; ctx.Err() == nil; i++ {
				start := time.Now()
				// The last call runs to its end: a cut one is no wait measured.
				if _, err := c.ask(context.WithoutCancel(ctx), measureAsk{Do: do, I: i, Key: key, At: time.Now(), Folder: folder}); err != nil {
					t.Errorf("%s %s: %v", name, do, err)
					return
				}
				mu.Lock()
				got[do] = append(got[do], time.Since(start))
				mu.Unlock()
				time.Sleep(rest)
			}
		})
	}
	for i := range 4 {
		loop("decision", fmt.Sprintf("%s-%d", name, i), 20*time.Millisecond)
	}
	loop("event", name, 50*time.Millisecond)
	loop("binding", name, 20*time.Millisecond)
	if long {
		loop("usage", name, 0)
		loop("backup", name, time.Second)
	}
	wg.Wait()
	for _, do := range []string{"decision", "event", "binding", "usage", "backup"} {
		say("beside %s %s: %s", name, do, spread(got[do]))
	}
}

func footprint(t *testing.T, name string, c *measureChild) {
	t.Helper()
	b, err := proc.Footprint(c.cmd.Process.Pid)
	if err != nil {
		say("memory %s: unread: %v", name, err)
		return
	}
	say("memory %s: %.1f MB", name, float64(b)/1e6)
}

func TestMeasureDatabaseProgram(t *testing.T) {
	if measured["RUN"] == "" {
		t.Skip("a measurement, run by hand")
	}
	base := measured["FOLDER"]
	socket := filepath.Join(base, "s")
	state := filepath.Join(base, "state")
	d := paths.Dirs{State: state}
	now := time.Now().UTC()
	n, sessions := number(t, "CALLS", 2000), number(t, "SESSIONS", 480)
	length := time.Duration(number(t, "SECONDS", 40)) * time.Second
	say("cpus=%d agents=%d sessions=%d model and tool calls=%d each", runtime.NumCPU(), measureAgents, sessions, sessions*1500)

	from := time.Now()
	measureSeed(t, d, sessions, now)
	// The first open makes the machine's database and what a later open finds.
	c := measureStart(t, "serve", state, socket, "yes")
	c.first(t, "binding")
	c.end(t)
	share, err := measureShare(d)
	if err != nil {
		t.Fatal(err)
	}
	say("database %s, seeded in %s, opened on %d threads and %d MiB", measureSizes(t, state), time.Since(from).Round(time.Second), share.Threads, share.Memory>>20)

	part := func(name string) bool { return measured["PART"] == "" || measured["PART"] == name }
	if part("starts") {
		measureStarts(t, "warm", state, socket, "yes", 20, false, false)
		measureStarts(t, "warm, no database opened", state, socket, "no", 10, false, false)
		if measured["COLD"] == "" {
			say("start cold: not measured, no line to drop the file cache")
		} else {
			measureStarts(t, "cold", state, socket, "yes", 5, true, false)
		}
		stop := measureSpin(t)
		measureStarts(t, "warm, every core busy", state, socket, "yes", 10, false, false)
		stop()
		// Killed with its log unmerged: the next start replays it.
		for _, mb := range []int64{2, 12} {
			killed := filepath.Join(base, "killed")
			measureCopy(t, state, killed)
			c := measureStart(t, "serve", killed, socket, "yes")
			c.first(t, "binding")
			grown := time.Now()
			measureGrow(t, c, killed, fmt.Sprintf("grow%d", mb), mb<<20, 150*time.Second)
			_ = c.cmd.Process.Kill()
			_ = c.cmd.Wait()
			say("killed %s, grown in %s", measureSizes(t, killed), time.Since(grown).Round(time.Second))
			measureStarts(t, fmt.Sprintf("warm, after a kill with a log of about %d MB", mb), killed, socket, "yes", 3, false, true)
		}
	}
	if part("calls") {
		c := measureStart(t, "serve", state, socket, "no")
		c.first(t, "ping")
		footprint(t, "the program, no database opened, just started", c)
		if _, _, err := calls(t.Context(), n, 10*time.Second, func(int) (time.Duration, error) {
			r, err := c.ask(t.Context(), measureAsk{Do: "ping"})
			return r.Took, err
		}); err != nil {
			t.Fatal(err)
		}
		footprint(t, "the program, no database opened, after its calls", c)
		c.end(t)
		c = measureStart(t, "serve", state, socket, "yes")
		c.first(t, "binding")
		footprint(t, "the program, databases open, just started", c)
		over := func(q measureAsk) (time.Duration, error) { r, err := c.ask(t.Context(), q); return r.Took, err }
		measureCalls(t, "socket, quiet", n, over)
		footprint(t, "the program, after the quiet calls", c)
		stop := measureSpin(t)
		measureCalls(t, "socket, every core busy", n, over)
		stop()
		c.end(t)
		measureInside(t, d, share, n)
	}
	if part("beside") {
		c := measureStart(t, "serve", state, socket, "yes")
		c.first(t, "binding")
		backups := filepath.Join(base, "backups")
		measureBeside(t, "quiet, no long question", c, backups, length/2, false)
		measureBeside(t, "quiet, usage and backup", c, backups, length, true)
		stop := measureSpin(t)
		measureBeside(t, "every core busy, no long question", c, backups, length/2, false)
		measureBeside(t, "every core busy, usage and backup", c, backups, length, true)
		stop()
		footprint(t, "the program, after usage and backups", c)
		say("database after %s", measureSizes(t, state))
		c.end(t)
	}
}

func measureInside(t *testing.T, d paths.Dirs, share spec.DatabaseShare, n int) {
	t.Helper()
	w, err := OpenFleetWriterOn(t.Context(), d, "acme", share)
	if err != nil {
		t.Fatal(err)
	}
	m, err := OpenMachineWriter(t.Context(), d)
	if err != nil {
		t.Fatal(err)
	}
	inside := func(q measureAsk) (time.Duration, error) {
		start := time.Now()
		_, err := measureDo(t.Context(), w, m, q)
		return time.Since(start), err
	}
	measureCalls(t, "one program, quiet", n, inside)
	stop := measureSpin(t)
	measureCalls(t, "one program, every core busy", n, inside)
	stop()
	if err := errors.Join(w.Close(), m.Close()); err != nil {
		t.Fatal(err)
	}
}
