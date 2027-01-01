//go:build cgo

package acceptance

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/runtime/claude/transcript"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/perf"
)

// A startedRun is the started budget's fleet and how long each part of its
// run takes.
type startedRun struct {
	agents, days int           // the fleet's size, and its history's days
	lines, jobs  int           // the ledger's lines in all, and the machine's job runs
	talks, calls int           // each agent's transcripts, and the tool calls in each
	warm, busy   time.Duration // the turns' begin before the busy window, and the window
	settle, rest time.Duration // the pause after it, and the rest's window
	every        time.Duration // between one agent's tool calls
	job          time.Duration // between two job starts
}

// The run that holds the limits, and the short one that only prints.
func startedRunOf(scale bool) startedRun {
	if scale {
		return startedRun{agents: 44, days: 3, lines: 100_000, jobs: 40_000, talks: 4, calls: 180, warm: time.Minute, busy: 10 * time.Minute, settle: 30 * time.Second, rest: time.Minute, every: 10 * time.Second, job: time.Minute / 11}
	}
	return startedRun{agents: 4, days: 1, lines: 4_000, jobs: 4_000, talks: 2, calls: 20, warm: 10 * time.Second, busy: 30 * time.Second, settle: 35 * time.Second, rest: 15 * time.Second, every: 4 * time.Second, job: time.Minute / 11}
}

// Everything skein runs for a fleet is inside its limits, busy and at rest:
// the Engine and skein-database, and beside them each process a session
// starts for a hook, each wait beside an agent at its prompt, each start of a
// job run, and a person's `fleet show` every ten seconds. The sum is a figure of its own, so work
// moved out of one into another is no gain in it.
//
// The fleet is the silent budget's, of 44 agents with three days of history,
// a ledger of 100,000 lines and a check that came due, on a machine that kept
// 40,000 job runs and four transcripts of about 7 MB an agent. In the busy window each agent has a
// tool call every ten seconds, and every sixth time ends its turn and begins
// another, and eleven job runs start a minute. Then every agent stops, and the rest
// is read with each one's wait beside it, and at last each is sent a note, which
// its wait wakes it for. Each hook is the program the hooks.json of the
// sessions' own plugin names, as the release's skein wrote it, with the arguments it names, and its CPU is what the system counted
// for that process when it ended. The stand-ins the Engine starts are in no
// figure, nor is the memory of a hook that ends at once.
//
// No hook may be refused or fail, none may be lost from the fleet's database,
// and the run may not fall behind its own clock.
//
// It runs only with SKEIN_BENCH=1, and holds its limits only with
// SKEIN_BUDGET_SCALE=1.
//
// What it costs when this fails: a fleet's machine pays for processes no
// figure shows, as 20 waits held 641 MB beside an Engine read alone.
func TestTheStartedBudgetHoldsEveryProcess(t *testing.T) {
	t.Parallel()
	if os.Getenv("SKEIN_BENCH") != "1" {
		t.Log("started budget   not run: it runs a real Engine on a busy fleet only with SKEIN_BENCH=1")
		return
	}
	limits, err := perf.ReadStartedLimits()
	if err != nil {
		t.Fatal(err)
	}
	scale := os.Getenv("SKEIN_BUDGET_SCALE") == "1"
	run := startedRunOf(scale)
	m := quietFleet(t, installedEngine(t, nil), run.agents, func(ctx context.Context, env map[string]string) {
		s := perf.FleetDB{Agents: run.agents, Days: run.days, Events: 300, Ledger: (run.lines + run.agents*run.days - 1) / (run.agents * run.days), PayloadEvery: 8, PayloadBytes: 16 << 10, Recent: 300, Seed: 1, Fleet: "tidy", Agent: "builder-%d"}
		began := time.Now()
		if err := perf.FillFleet(ctx, filepath.Join(stateOf(env), "tidy", "fleet.duckdb"), s, event.LocalMachine()); err != nil {
			t.Fatalf("the fleet's history: %v", err)
		}
		t.Logf("started budget   %d days of history written in %s", run.days, time.Since(began).Round(time.Second))
		began = time.Now()
		if err := perf.AppendJobRuns(ctx, paths.Dirs{State: stateOf(env)}, perf.FleetDB{JobRuns: run.jobs}, event.LocalMachine(), began); err != nil {
			t.Fatalf("the machine's job history: %v", err)
		}
		t.Logf("started budget   %d job runs written in %s", run.jobs, time.Since(began).Round(time.Second))
		declareJob(t, env)
	})
	ctx, cancel := context.WithTimeout(t.Context(), run.warm+run.busy+run.settle+run.rest+10*time.Minute)
	defer cancel()
	began := time.Now()
	size := talked(t, m.env, run)
	t.Logf("started budget   %d transcripts of %d MB in all written in %s", run.agents*run.talks, size>>20, time.Since(began).Round(time.Second))
	s := newSessions(t, m, run)
	t.Log("started budget   hooks.json runs: " + s.runs())
	s.each(func(a string) { s.tells(a, "SessionStart", "", `"source": "startup"`) })
	s.each(func(a string) { s.tells(a, "UserPromptSubmit", "", `"prompt": "go"`) })
	pause(ctx, t, run.warm)

	busy := s.window(ctx, t, run.busy, func() { s.work(ctx, run) })
	t.Log("started budget   " + s.said(run.busy))

	s.each(func(a string) { s.tells(a, "Stop", "", `"stop_hook_active": false`) })
	pause(ctx, t, run.settle)
	if n := len(s.living()); n != run.agents {
		t.Errorf("%d waits run beside %d agents at their prompt", n, run.agents)
	}
	rest := s.window(ctx, t, run.rest, nil)
	t.Log("started budget   " + s.woken(ctx))
	s.close()
	s.lost(ctx, t)

	cpu := runnerCPU(t)
	for _, w := range []struct {
		what   string
		figs   []perf.Figure
		limits perf.SilentLimits
	}{
		{fmt.Sprintf("everything skein runs, %d busy agents, a window of %s", run.agents, run.busy), busy, limits.Busy.On(cpu)},
		{fmt.Sprintf("everything skein runs, %d agents at their prompt, a window of %s", run.agents, run.rest), rest, limits.Rest.On(cpu)},
	} {
		t.Log("\n" + perf.SilentTable(w.what, w.figs, w.limits))
		if scale {
			for _, broken := range perf.CheckSilent(w.figs, w.limits) {
				t.Error(broken)
			}
		}
	}
	if !scale {
		t.Log("started budget   limits not held: this short run prints them, and SKEIN_BUDGET_SCALE=1 holds them")
	}
}

// liveTalk is how the live session of agent a is written on, one talk an agent.
func liveTalk(id, folder string, a int) *perf.Talk {
	return perf.NewTalk(id, folder, uint64(a)+1)
}

// talked writes each agent's transcripts, its live session's and those of
// the sessions before it, and is their bytes.
func talked(t *testing.T, env map[string]string, run startedRun) (size int64) {
	t.Helper()
	for a, name := range builders(run.agents) {
		folder := filepath.Join(env[clitest.VarData], "skein", "tidy", "agents", name)
		for k := range run.talks {
			id := launchedSession(t, env, "tidy", name)
			if k > 0 {
				id = fmt.Sprintf("00000000-0000-4000-8000-%06d%06d", k, a)
			}
			p := transcript.Path(env["CLAUDE_CONFIG_DIR"], folder, id)
			if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
				t.Fatal(err)
			}
			var b bytes.Buffer
			talk, at := perf.NewTalk(id, folder, uint64(1000*k+a+1_000_000)), time.Now().Add(-time.Duration(k+1)*3*time.Hour)
			for i := range run.calls {
				if err := talk.Call(&b, at.Add(time.Duration(i)*time.Minute)); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(p, b.Bytes(), 0o600); err != nil {
				t.Fatal(err)
			}
			size += int64(b.Len())
		}
	}
	return size
}

// declareJob gives the machine of env a tests job, with slots for every run.
func declareJob(t *testing.T, env map[string]string) {
	t.Helper()
	p := filepath.Join(env[clitest.VarConfig], "skein", "machine.toml")
	was, err := os.ReadFile(p)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	if err := errors.Join(os.MkdirAll(filepath.Dir(p), 0o700),
		os.WriteFile(p, append(was, "\n[jobs.tests]\nslots = 16\ncommands = [\"Bash(go test *)\"]\n"...), 0o600)); err != nil {
		t.Fatal(err)
	}
}

// sessions plays the sessions of a fleet's agents: it starts for each event
// the processes hooks.json names, and counts what they cost.
type sessions struct {
	t      *testing.T
	m      quietMachine
	agents []string
	folder map[string]string
	id     map[string]string
	env    map[string]map[string]string
	talk   map[string]*perf.Talk // what each session writes on in its transcript
	skein  string                // the release's, whose hooks.json it is

	mu     sync.Mutex
	waits  map[*clitest.HookRun]*wait // the ones that run
	over   sync.WaitGroup             // the ones that ran
	cpu    map[string]time.Duration   // what the ended ones took, by whose they are
	took   map[string][]time.Duration // how long each took, by whose
	told   int                        // the events told, one row each in the fleet's database
	slow   []string
	failed []string // the hooks that refused or failed
	late   int      // the calls begun over a second behind their time
}

// A wait is one process beside an agent at its prompt; code and cpu, all it
// took with the children it waited for, are there once done is closed.
type wait struct {
	agent string
	done  chan struct{}
	code  int
	cpu   time.Duration
}

func newSessions(t *testing.T, m quietMachine, run startedRun) *sessions {
	t.Helper()
	s := &sessions{t: t, m: m, agents: builders(run.agents), folder: map[string]string{}, id: map[string]string{}, env: map[string]map[string]string{}, talk: map[string]*perf.Talk{},
		waits: map[*clitest.HookRun]*wait{}, cpu: map[string]time.Duration{}, took: map[string][]time.Duration{}}
	for i, a := range s.agents {
		// the session's own process is this test's: a wait watches its parent where no pid is named
		env := map[string]string{"CLAUDE_PID": ""}
		maps.Copy(env, m.env)
		for line := range strings.Lines(sessionEnv(t, m.env, "tidy_"+a)) {
			if k, v, ok := strings.Cut(strings.TrimSpace(line), "="); ok && strings.HasPrefix(k, "SKEIN_") {
				env[k] = v
			}
		}
		s.env[a], s.id[a] = env, launchedSession(t, m.env, "tidy", a)
		s.folder[a] = filepath.Join(m.env[clitest.VarData], "skein", "tidy", "agents", a)
		s.talk[a] = liveTalk(s.id[a], s.folder[a], i)
	}
	s.skein = m.skein
	return s
}

// each does one thing for every agent in turn.
func (s *sessions) each(do func(agent string)) {
	for _, a := range s.agents {
		do(a)
	}
}

// tells is one event of a's session, told to each process hooks.json starts
// for it, side by side: it returns once those a session waits for ended.
func (s *sessions) tells(a, kind, tool, fields string) {
	entries, err := perf.EntriesFor(s.m.hooks, kind, tool)
	if err != nil {
		s.t.Error(err)
		return
	}
	in := fmt.Sprintf(`{"session_id": %q, "cwd": %q, "hook_event_name": %q, %s}`, s.id[a], s.folder[a], kind, fields)
	var held sync.WaitGroup
	for _, e := range entries {
		began := time.Now()
		h := clitest.StartHook(s.t, e.Program, s.folder[a], s.env[a], in, e.Args...)
		switch {
		case h == nil:
		case e.Async:
			s.beside(a, h)
		default:
			held.Go(func() {
				r := s.ended(h, perf.StartedHooks)
				s.apart(kind+" "+tool, time.Since(began))
				if r.Code != 0 || strings.Contains(r.Stdout, `"deny"`) {
					s.mu.Lock()
					defer s.mu.Unlock()
					s.failed = append(s.failed, fmt.Sprintf("%s's %s %s: exit %d: %s", a, kind, tool, r.Code, r.Out()))
				}
			})
		}
	}
	held.Wait()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.told++
}

// ended waits for h and counts what it took as of's.
func (s *sessions) ended(h *clitest.HookRun, of string) clitest.Result {
	r, took, cpu := h.Wait()
	s.mu.Lock()
	defer s.mu.Unlock()
	if w := s.waits[h]; w != nil {
		w.code, w.cpu = r.Code, cpu
		close(w.done)
	}
	delete(s.waits, h)
	s.cpu[of] += cpu
	s.took[of] = append(s.took[of], took)
	return r
}

// apart keeps what one kind of hook took, by kind and tool.
func (s *sessions) apart(what string, took time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.took["of "+what] = append(s.took["of "+what], took)
	if took > 40*time.Millisecond {
		s.slow = append(s.slow, fmt.Sprintf("%.3f %d %s", float64(time.Now().Add(-took).UnixMilli())/1000, took.Milliseconds(), what))
	}
}

// beside leaves h running beside a's session, as one of the waits.
func (s *sessions) beside(a string, h *clitest.HookRun) {
	s.mu.Lock()
	s.waits[h] = &wait{agent: a, done: make(chan struct{})}
	s.mu.Unlock()
	s.over.Go(func() { s.ended(h, perf.StartedWaits) })
}

// living is the waits that run now.
func (s *sessions) living() []*clitest.HookRun {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Collect(maps.Keys(s.waits))
}

func (s *sessions) lives(h *clitest.HookRun) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.waits[h] != nil
}

// close ends every wait, as its session's end does, and waits for the last.
func (s *sessions) close() {
	for _, h := range s.living() {
		h.End()
	}
	s.over.Wait()
}

// woken sends each agent at its prompt a note, one after another, and is
// what a wake-up costs in one line: the CPU its wait took from the last read
// before the note to its end, the skein it starts to look among it, and how
// long from the send to that end, when the session wakes. The CPU of the send
// itself and of the Engine is not in it.
func (s *sessions) woken(ctx context.Context) string {
	var cpu, took []time.Duration
	for _, h := range s.living() {
		s.mu.Lock()
		w := s.waits[h]
		s.mu.Unlock()
		before, err := perf.ReadProcess(h.Pid())
		if w == nil || err != nil || !before.CPURead {
			s.t.Errorf("a wait before its note, process %d: %v %s", h.Pid(), err, before.CPUUnread)
			continue
		}
		began := time.Now()
		r := clitest.RunAt(s.t, s.skein, s.m.dir, s.m.env, "agent", "send", w.agent, "the review is yours") //nolint:contextcheck // clitest runs the binary under its own timeout
		if r.Code != 0 || !strings.Contains(r.Out(), notePosted) {
			s.t.Errorf("the note to %s: exit %d:\n%s", w.agent, r.Code, r.Out())
			continue
		}
		select {
		case <-ctx.Done():
			s.t.Fatalf("the wake-ups: %v", ctx.Err())
		case <-time.After(40 * time.Second): // past a wait's own look at its files, each 30 s
			s.t.Errorf("40s after its note %s still waits", w.agent)
			continue
		case <-w.done:
		}
		if w.code != 2 {
			s.t.Errorf("%s's wait ended with exit %d at its note, want 2, which wakes the session", w.agent, w.code)
		}
		cpu, took = append(cpu, w.cpu-before.CPU), append(took, time.Since(began))
	}
	if len(cpu) == 0 {
		return "wake-ups: none"
	}
	slices.Sort(cpu)
	slices.Sort(took)
	at := func(of []time.Duration, q float64) time.Duration {
		return of[int(q*float64(len(of)-1))].Round(time.Millisecond)
	}
	return fmt.Sprintf("wake-ups: %d, CPU of each p50 %s most %s; from the send to the wake p50 %s p95 %s most %s",
		len(cpu), at(cpu, 0.5), at(cpu, 1), at(took, 0.5), at(took, 0.95), at(took, 1))
}

// runs is the program each event of the run starts, in one line, and fails
// where hooks.json names one outside the release's own folder.
func (s *sessions) runs() string {
	var out []string
	for _, kind := range []string{"SessionStart", "UserPromptSubmit", "PreToolUse", "PostToolUse", "Stop"} {
		entries, err := perf.EntriesFor(s.m.hooks, kind, "")
		if err != nil {
			s.t.Error(err)
		}
		for _, e := range entries {
			if filepath.Dir(e.Program) != filepath.Dir(s.skein) {
				s.t.Errorf("%s runs %s, which is not beside %s", kind, e.Program, s.skein)
			}
			out = append(out, kind+" "+filepath.Base(e.Program)+map[bool]string{true: " (wait)"}[e.Async])
		}
	}
	return strings.Join(slices.Compact(out), ", ")
}

// work is the busy window: each agent's calls, each at its own time, and a
// person's look at the fleet.
func (s *sessions) work(ctx context.Context, run startedRun) {
	began := time.Now()
	s.mu.Lock()
	s.took, s.late = map[string][]time.Duration{}, 0
	s.mu.Unlock()
	var all sync.WaitGroup
	for i, a := range s.agents {
		all.Go(func() {
			first := began.Add(time.Duration(i) * run.every / time.Duration(len(s.agents)))
			for k := 0; ctx.Err() == nil; k++ {
				at := first.Add(time.Duration(k) * run.every)
				if at.Sub(began) >= run.busy {
					return
				}
				if time.Since(at) > time.Second {
					s.mu.Lock()
					s.late++
					s.mu.Unlock()
				}
				time.Sleep(time.Until(at)) //nolint:forbidigo // the run keeps its own clock: a session does nothing until then
				s.step(a, i, k)            //nolint:contextcheck // a hook is started as its session starts it, and ended by the session's end
			}
		})
	}
	// beside them: a person looks at the fleet, and agents start job runs
	now := func(of string, every time.Duration, most int, args ...string) {
		for at := began.Add(every / 2); at.Sub(began) < run.busy && ctx.Err() == nil; at = at.Add(every) {
			time.Sleep(time.Until(at))                                          //nolint:forbidigo // the run keeps its own clock: a session does nothing until then
			h := clitest.StartHook(s.t, s.skein, s.m.dir, s.m.env, "", args...) //nolint:contextcheck // a hook is started as its session starts it, and ended by the session's end
			if h == nil {
				return
			}
			if r := s.ended(h, of); r.Code < 0 || r.Code > most {
				s.t.Errorf("skein %s: exit %d:\n%s", strings.Join(args, " "), r.Code, r.Out())
			}
		}
	}
	all.Go(func() { now(perf.StartedShows, run.every, 1, "fleet", "show") }) // 1: an agent needs a person
	all.Go(func() { now(perf.StartedJobs, run.job, 0, "job", "tests", "--", "git", "--version") })
	all.Wait()
}

// step is agent a's k-th step: a tool call that takes a second, or its turn's
// end and, two seconds after, the next one's prompt.
func (s *sessions) step(a string, i, k int) {
	if k%6 == 5 {
		s.tells(a, "Stop", "", `"stop_hook_active": false`)
		time.Sleep(2 * time.Second) //nolint:forbidigo // the run keeps its own clock: a session does nothing until then
		s.tells(a, "UserPromptSubmit", "", `"prompt": "go on"`)
		return
	}
	call := []struct{ tool, input string }{
		{"Bash", `{"command": "ls -la"}`},
		{"Read", `{"file_path": "/work/a.go"}`},
		{"Edit", `{"file_path": "/work/a.go", "old_string": "a", "new_string": "b"}`},
	}[k%3]
	fields := fmt.Sprintf(`"tool_name": %q, "tool_input": %s, "tool_use_id": "toolu_%d_%d"`, call.tool, call.input, i, k)
	s.writesOn(a)
	s.tells(a, "PreToolUse", call.tool, fields)
	time.Sleep(time.Second) //nolint:forbidigo // the run keeps its own clock: a session does nothing until then
	s.tells(a, "PostToolUse", call.tool, fields+`, "tool_response": {"stdout": "`+strings.Repeat("a line of output ", 60)+`"}`)
}

// writesOn has a's session write one more call to its transcript.
func (s *sessions) writesOn(a string) {
	f, err := os.OpenFile(transcript.Path(s.m.env["CLAUDE_CONFIG_DIR"], s.folder[a], s.id[a]), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		s.t.Error(err)
		return
	}
	if err := errors.Join(s.talk[a].Call(f, time.Now()), f.Close()); err != nil {
		s.t.Error(err)
	}
}

// said is the hooks of the busy window in one line; one that failed, or a
// call begun late, fails the test.
func (s *sessions) said(window time.Duration) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.failed) > 0 {
		s.t.Errorf("%d hooks failed or refused, the first %s", len(s.failed), s.failed[0])
	}
	if s.late > 0 {
		s.t.Errorf("%d calls began over a second late: the machine did not keep up with the run", s.late)
	}
	s.t.Logf("PROBE busy %d %d", time.Now().Add(-window).Unix(), time.Now().Unix())
	for _, l := range s.slow {
		s.t.Logf("PROBE slow %s", l)
	}
	line := ""
	for _, of := range []string{perf.StartedHooks, perf.StartedJobs, perf.StartedShows} {
		took := slices.Sorted(slices.Values(s.took[of]))
		if len(took) == 0 {
			s.t.Errorf("no %s ended in the busy window", of)
			continue
		}
		at := func(q float64) time.Duration { return took[int(q*float64(len(took)-1))].Round(time.Millisecond) }
		line += fmt.Sprintf("%s: %d in %s, p50 %s p95 %s p99 %s most %s; ", of, len(took), window, at(0.5), at(0.95), at(0.99), at(1))
	}
	for of, all := range s.took {
		if strings.HasPrefix(of, "of ") && len(all) > 0 {
			took, sum := slices.Sorted(slices.Values(all)), time.Duration(0)
			for _, d := range took {
				sum += d
			}
			at := func(q float64) float64 { return float64(took[int(q*float64(len(took)-1))].Microseconds()) / 1000 }
			s.t.Logf("apart: %s: %d, mean %.2f p50 %.2f p90 %.2f p95 %.2f p99 %.2f most %.2f ms", of, len(took), float64(sum.Microseconds())/1000/float64(len(took)), at(.5), at(.9), at(.95), at(.99), at(1))
		}
	}
	return line + fmt.Sprintf("%d late, %d failed", s.late, len(s.failed))
}

// window is what everything skein runs costs over d, while during runs: the
// CPU of each, the two programs' wake-ups, and the mean of each one's memory.
func (s *sessions) window(ctx context.Context, t *testing.T, d time.Duration, during func()) []perf.Figure {
	t.Helper()
	before := s.spent()
	var all sync.WaitGroup
	if during != nil {
		all.Go(during)
	}
	var reads [][]perf.Figure
	all.Go(func() {
		for began := time.Now(); time.Since(began) < d && ctx.Err() == nil; time.Sleep(d / 20) { //nolint:forbidigo // a read each twentieth of the window
			reads = append(reads, s.memory())
		}
	})
	figs, err := perf.SampleQuiet(ctx, s.m.watched, d, perf.ReadProcess)
	all.Wait()
	if err != nil {
		t.Fatal(err)
	}
	after := s.spent()
	programs := []string{"engine", "database"}
	for _, of := range []string{perf.StartedHooks, perf.StartedWaits, perf.StartedJobs, perf.StartedShows} {
		figs = append(figs, perf.CPUFigure(of, after[of]-before[of], d))
	}
	figs = append(figs, perf.SumFigure(perf.SilentCPU, perf.StartedTogether, figs, append(programs, perf.StartedHooks, perf.StartedWaits, perf.StartedJobs, perf.StartedShows)...))
	figs = append(figs, perf.MeanFigures(reads)...)
	return append(figs, perf.SumFigure(perf.SilentMemory, perf.StartedTogether, figs, append(programs, perf.StartedWaits)...))
}

// spent is the CPU time taken so far, by whose: what each ended process took,
// and for the waits what the ones that run have taken too.
func (s *sessions) spent() map[string]time.Duration {
	var live time.Duration
	for _, h := range s.living() {
		r, err := perf.ReadProcess(h.Pid())
		switch {
		case err == nil && r.CPURead:
			live += r.CPU
		case s.endsSoon(h): // counted as it ended
		default:
			s.t.Errorf("a wait's CPU, process %d: %v %s", h.Pid(), err, r.CPUUnread)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := maps.Clone(s.cpu)
	out[perf.StartedWaits] += live
	return out
}

// endsSoon is whether h, which a read could not find, is seen to have ended.
func (s *sessions) endsSoon(h *clitest.HookRun) bool {
	for range 50 {
		if !s.lives(h) {
			return true
		}
		time.Sleep(20 * time.Millisecond) //nolint:forbidigo // sleep-polls: a real process ends, which its own waiter sees
	}
	return false
}

// memory is one read of each program's memory and of the waits' together.
func (s *sessions) memory() []perf.Figure {
	figs, err := perf.SampleMemory(perf.SilentMemory, s.m.watched, perf.ReadProcess)
	if err != nil {
		s.t.Error(err)
	}
	waits := perf.PidRead{MemoryRead: true}
	for _, h := range s.living() {
		r, err := perf.ReadProcess(h.Pid())
		switch {
		case err == nil && r.MemoryRead:
			waits.Memory += r.Memory
		case s.endsSoon(h):
		default:
			waits.MemoryRead, waits.MemoryUnread = false, fmt.Sprintf("process %d: %v %s", h.Pid(), err, r.MemoryUnread)
		}
	}
	return append(figs, perf.MemoryFigure(perf.SilentMemory, perf.StartedWaits, waits))
}

// lost ends both programs and holds the fleet's database to a row for each
// event told.
func (s *sessions) lost(ctx context.Context, t *testing.T) {
	t.Helper()
	s.m.end()
	after, err := s.m.rows(ctx)
	if err != nil {
		t.Fatalf("the fleet's rows after the run: %v", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if got := after["events"] - s.m.before["events"]; got != int64(s.told) {
		t.Errorf("the fleet's database gained %d events of the %d told", got, s.told)
	}
}

// pause waits for d, or fails the test where ctx ends first.
func pause(ctx context.Context, t *testing.T, d time.Duration) {
	t.Helper()
	select {
	case <-ctx.Done():
		t.Fatalf("a pause of the run: %v", ctx.Err())
	case <-time.After(d):
	}
}
