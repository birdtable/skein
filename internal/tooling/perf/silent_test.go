package perf

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-proc/proc"
	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// refusedSwitches is why a planted read has no context switches.
const refusedSwitches = "the system refused them"

// The silent budget's judge holds each figure to its limit: a figure over
// its limit fails, naming whose, the figure, the value and the limit; a
// figure under it, or with no limit, passes; a figure not read that has a
// limit fails, since a broken read would hold nothing; and a limit no
// figure answers fails, since it holds nothing either. The table prints
// each figure with its limit and target, and an unread one with why.
//
// What it costs when this fails: an Engine that wakes to work at rest
// passes the drain, and a quiet fleet costs a core's share again unseen.
func TestTheSilentJudgeHoldsEachFigureToItsLimit(t *testing.T) {
	t.Parallel()
	limits := SilentLimits{
		SilentCPU:     {"engine": {Limit: new(0.4), Target: new(0.1)}, "worker": {Limit: new(0.4), Target: new(0.1)}},
		SilentWakeups: {"engine": {Limit: new(2100.0)}, "worker": {Target: new(1.0)}},
	}
	quiet := []Figure{
		{Name: SilentCPU, Of: "engine", Value: 0.02, Read: true},
		{Name: SilentCPU, Of: "worker", Value: 0.4, Read: true},
		{Name: SilentWakeups, Of: "engine", Value: 1800, Read: true},
		{Name: SilentWakeups, Of: "worker", Unread: refusedSwitches},
	}
	if got := CheckSilent(quiet, limits); len(got) != 0 {
		t.Errorf("a fleet at its limits failed: %q", got)
	}

	planted := []Figure{
		{Name: SilentCPU, Of: "engine", Value: 0.52, Read: true}, // a ticker that works 5 ms a second
		{Name: SilentCPU, Of: "worker", Value: 0.01, Read: true},
		{Name: SilentWakeups, Of: "engine", Unread: refusedSwitches},
		{Name: SilentWakeups, Of: "worker", Value: 9000, Read: true}, // no limit: printed, not held
	}
	got := CheckSilent(planted, limits)
	want := []string{
		"engine cpu_core_pct: 0.52 % of a core, over its limit of 0.4",
		"engine wakeups_per_s: unread (the system refused them), and its limit of 2100 holds nothing unread",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("the planted fleet's breaks:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	if got := CheckSilent(quiet[:3], limits); len(got) != 0 {
		t.Errorf("a figure with no limit, left out, failed: %q", got)
	}
	got = CheckSilent(quiet[1:], limits)
	if len(got) != 1 || got[0] != "engine cpu_core_pct: a limit of 0.4, and the run measured no such figure" {
		t.Errorf("a limit nothing measured: %q", got)
	}

	table := SilentTable("silent budget: 9 agents at their prompt, 1m0s", planted, limits)
	for _, want := range []string{"silent budget: 9 agents at their prompt", "cpu_core_pct", "0.52", "0.4", "0.1", "% of a core",
		"unread", "(the system refused them)", "9000", "no limit"} {
		if !strings.Contains(table, want) {
			t.Errorf("the table has no %q:\n%s", want, table)
		}
	}
}

// silentPrograms are the programs the silent run measures, as its figures
// name them.
func silentPrograms() []string { return []string{"engine", "database"} }

// Each program's CPU is held to the limit of the CPU the run is on: a reading
// that passes on a slow model is red on a fast one, by each model's own limit
// in silent.json. The other figures' limits are the same on any CPU.
//
// What it costs when this fails: a program that costs a quarter more passes on
// a fast runner, or a slow runner reds a change that cost nothing.
func TestTheCPULimitIsTheRunnersOwn(t *testing.T) {
	t.Parallel()
	limits, err := ReadSilentLimits()
	if err != nil {
		t.Fatal(err)
	}
	for _, of := range silentPrograms() {
		t.Run(of, func(t *testing.T) {
			t.Parallel()
			cpuLimitIsTheRunnersOwn(t, limits, of)
		})
	}
}

func cpuLimitIsTheRunnersOwn(t *testing.T, limits SilentLimits, of string) {
	t.Helper()
	byCPU := limits[SilentCPU][of].ByCPU
	if len(byCPU) == 0 {
		t.Fatalf("silent.json holds the CPU of the %s on no model", of)
	}
	for cpu, most := range byCPU {
		on := limits.On(cpu)
		at := func(v float64) []string {
			return CheckSilent([]Figure{{Name: SilentCPU, Of: of, Value: v, Read: true}}, SilentLimits{SilentCPU: {of: on[SilentCPU][of]}})
		}
		if got := at(most); len(got) != 0 {
			t.Errorf("%s: a reading at its limit failed: %q", cpu, got)
		}
		want := fmt.Sprintf("%s cpu_core_pct: %s %% of a core, over its limit of %s", of, figureNum(most+0.01), figureNum(most))
		if got := at(most + 0.01); len(got) != 1 || got[0] != want {
			t.Errorf("%s: a reading over its limit: %q, want %q", cpu, got, want)
		}
		if l := on[SilentWakeups][of].Limit; l == nil || *l != *limits[SilentWakeups][of].Limit {
			t.Errorf("%s: the wake-ups' limit is %v, want the one every CPU has", cpu, l)
		}
	}
}

// On a CPU with no limit the figure is printed, the table says it is not held
// and names the CPU, and nothing is red for that alone; every other figure is
// held as on any. A CPU nobody could read is red, since every limit by CPU
// would hold nothing from then on.
//
// What it costs when this fails: a run on a new kind of runner is green as if
// it had held the Engine's CPU, or red for the machine it was given.
func TestACPUWithNoLimitIsSaidNotHeld(t *testing.T) {
	t.Parallel()
	limits := SilentLimits{
		SilentCPU:     {"engine": {ByCPU: map[string]float64{"Acme One": 0.4}, Target: new(0.1)}},
		SilentWakeups: {"engine": {Limit: new(55.0)}},
	}
	figs := []Figure{{Name: SilentCPU, Of: "engine", Value: 3, Read: true}, {Name: SilentWakeups, Of: "engine", Value: 60, Read: true}}

	on := limits.On("Acme Two")
	const why = "(not held: no limit for the runner's CPU, Acme Two)"
	if table := SilentTable("a run", figs, on); strings.Count(table, why) != 1 || !strings.Contains(table, " 3 ") {
		t.Errorf("the table does not give the figure and say %q once:\n%s", why, table)
	}
	if got := CheckSilent(figs, on); len(got) != 1 || !strings.HasPrefix(got[0], "engine wakeups_per_s: 60 ") {
		t.Errorf("on a CPU with no limit: %q, want the wake-ups' alone", got)
	}
	if table := SilentTable("a run", figs, limits.On("Acme One")); strings.Contains(table, notHeldCell) {
		t.Errorf("a CPU with a limit is said not held:\n%s", table)
	}

	const unread = "engine cpu_core_pct: the runner's CPU was not read, and the limit is by CPU"
	for name, l := range map[string]SilentLimits{"a CPU not read": limits.On(""), "a run that never said its CPU": limits} {
		if got := CheckSilent(figs[:1], SilentLimits{SilentCPU: l[SilentCPU]}); len(got) != 1 || got[0] != unread {
			t.Errorf("%s: %q, want %q", name, got, unread)
		}
	}
}

// The CPU's model is lscpu's first model name, as the hosted run's own line
// takes it, and none where lscpu names none.
//
// What it costs when this fails: no runner has a limit, and every run says so.
func TestTheRunnersCPUIsTheModelLscpuNames(t *testing.T) {
	t.Parallel()
	const said = "Architecture:             x86_64\n  CPU op-mode(s):         32-bit, 64-bit\nVendor ID:                AuthenticAMD\n" +
		"  BIOS Model name:        virt  CPU @ 2.0GHz\n  Model name:             AMD EPYC 7763 64-Core Processor\n    CPU family:           25\n"
	for out, want := range map[string]string{said: "AMD EPYC 7763 64-Core Processor", "Architecture: aarch64\n": "", "": ""} {
		if got := RunnerCPU(out); got != want {
			t.Errorf("of %q: %q, want %q", out, got, want)
		}
	}
}

// The silent limits read from the file beside them, and each names a
// figure the run measures and a process it reads: a limit of a misspelled
// figure would hold nothing.
func TestTheSilentLimitsNameWhatTheRunMeasures(t *testing.T) {
	t.Parallel()
	l, err := ReadSilentLimits()
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range silentUnits {
		if _, ok := l[u.figure]; !ok {
			t.Errorf("silent.json has no row for %s, which the run measures", u.figure)
		}
	}
	for figure, by := range l {
		if _, ok := unitOf(figure); !ok {
			t.Errorf("silent.json holds %q, a figure the run does not measure", figure)
		}
		for of, lim := range by {
			if !silentOf(figure, of) {
				t.Errorf("silent.json holds %s of %q, which the run does not read", figure, of)
			}
			if lim.Limit != nil && lim.ByCPU != nil {
				t.Errorf("silent.json holds %s of %s to one limit and to limits by CPU: %+v", figure, of, lim)
			}
			for cpu, most := range lim.ByCPU {
				if cpu != strings.TrimSpace(cpu) || cpu == "" || most <= 0 {
					t.Errorf("silent.json holds %s of %s to %v on the CPU %q, which no run's line names, or which holds nothing", figure, of, most, cpu)
				}
			}
			if lim.Limit != nil && *lim.Limit < 0 || lim.Target != nil && *lim.Target < 0 {
				t.Errorf("silent.json holds %s of %s below 0: %+v", figure, of, lim)
			}
		}
	}
}

// Every figure the run reads has a limit, of each process, each tool and any
// table: one without is printed and never red, whatever it comes to.
//
// What it costs when this fails: a figure of the quiet fleet grows for
// months under a green run that prints it.
func TestEverySilentFigureHasALimit(t *testing.T) {
	t.Parallel()
	limits, err := ReadSilentLimits()
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range silentUnits {
		read := silentPrograms()
		switch u.figure {
		case SilentCallsPre, SilentCallsPost:
			read = SilentTools
		case SilentRows:
			read = []string{anyTable}
		}
		for _, of := range read {
			if l := limits[u.figure][of]; l.Limit == nil && len(l.ByCPU) == 0 {
				t.Errorf("silent.json holds no limit for %s of %s", u.figure, of)
			}
		}
	}
}

// The sampler's figures from a window's reads: the CPU it took as a percent
// of one core and the context switches a second; a pid that names another
// process by the window's end, a figure a read did not give, and a CPU time
// that went back each leave the figure unread with why, never 0; a process
// gone within the window has its figures unread, and one the first read
// can't find is an error.
//
// What it costs when this fails: a quiet fleet's figure reads 0 where it
// was not read, and the budget passes a process it never measured.
func TestTheSamplerReadsEachFigureOverItsWindow(t *testing.T) {
	t.Parallel()
	born := time.Unix(1_790_000_000, 0)
	before := PidRead{At: born, Born: born, CPU: time.Second, CPURead: true, Switches: 100, SwitchesRead: true}
	after := PidRead{At: born.Add(10 * time.Second), Born: born, CPU: time.Second + 50*time.Millisecond, CPURead: true, Switches: 110, SwitchesRead: true}
	got := Rates("engine", []PidRead{before, after})
	if len(got) != 2 || !got[0].Read || fmt.Sprintf("%.3f", got[0].Value) != "0.500" || !got[1].Read || got[1].Value != 1 {
		t.Errorf("5 ms of CPU a second and a switch a second: %+v, want 0.5%% of a core and 1 a second", got)
	}

	other := after
	other.Born = born.Add(time.Hour)
	for _, f := range Rates("engine", []PidRead{before, other}) {
		if f.Read || !strings.Contains(f.Unread, "another process") {
			t.Errorf("a pid that names another process: %+v, want unread", f)
		}
	}
	unreadSwitches := after
	unreadSwitches.SwitchesRead, unreadSwitches.SwitchesUnread = false, refusedSwitches
	if got := Rates("worker", []PidRead{before, unreadSwitches}); got[1].Read || got[1].Unread != refusedSwitches || !got[0].Read {
		t.Errorf("switches not read: %+v, want the wake-ups unread with the read's reason and the CPU read", got)
	}
	back := after
	back.CPU = 0
	if got := Rates("worker", []PidRead{before, back}); got[0].Read || got[0].Unread != "its CPU time went back" {
		t.Errorf("a CPU time that went back: %+v", got[0])
	}
	for _, f := range Rates("worker", []PidRead{before}) {
		if f.Read {
			t.Errorf("one read alone: %+v, want unread", f)
		}
	}

	reads := 0
	read := func(pid int) (PidRead, error) {
		reads++
		switch {
		case pid == 2 && reads > 2:
			return PidRead{}, errors.New("perf: process 2: no process has the pid")
		case reads > 2:
			return after, nil
		}
		return before, nil
	}
	figs, err := SampleQuiet(t.Context(), []Watched{{"engine", 1}, {"worker", 2}}, time.Millisecond, read)
	if err != nil || len(figs) != 4 {
		t.Fatalf("a window of two processes: %+v, %v", figs, err)
	}
	if figs[0].Of != "engine" || !figs[0].Read || figs[2].Of != "worker" || figs[2].Read || !strings.Contains(figs[2].Unread, "ended within the window") {
		t.Errorf("an engine read twice and a worker gone by the second read: %+v", figs)
	}
	if _, err := SampleQuiet(t.Context(), []Watched{{"engine", 3}}, time.Millisecond, func(int) (PidRead, error) {
		return PidRead{}, errors.New("no process has the pid")
	}); err == nil {
		t.Error("a process the first read can't find gave figures")
	}
}

// An ended thread takes its switches with it, so a count can fall: the
// interval it fell in is left out of the rate, its time with it, and a
// window most of which fell so is unread, never a low figure.
//
// What it costs when this fails: a thread that ends in the window hides
// every wake-up before it, and an Engine that wakes all day reads as quiet.
func TestWakeupsLeaveOutTheIntervalAThreadEndedIn(t *testing.T) {
	t.Parallel()
	at := time.Unix(1_790_000_000, 0)
	counted := func(counts ...uint64) Figure {
		var reads []PidRead
		for i, n := range counts {
			reads = append(reads, PidRead{At: at.Add(time.Duration(i) * 10 * time.Second), Born: at, CPURead: true, Switches: n, SwitchesRead: true})
		}
		return Rates("engine", reads)[1]
	}
	if f := counted(100, 200, 50, 150, 250); !f.Read || f.Value != 10 {
		t.Errorf("100 switches in each of three intervals and a fall in one: %+v, want 10 a second", f)
	}
	if f := counted(100, 50, 150, 100, 200); f.Read || !strings.Contains(f.Unread, "went back in all but 20s of 40s") {
		t.Errorf("a count that fell in half the window: %+v, want it unread, saying so", f)
	}
}

// controlWindow is how long the controls sample their stand-ins: long
// enough that one tick of Linux's CPU clock, 10 ms, stays under the
// target's 0.1% of a core.
const controlWindow = 15 * time.Second

// The planted regressions, each a stand-in process run as this test
// binary's child (TestTheHelperRunsOnlyWhenRerun): quiet waits for its
// end; busy works 5 ms each second, 0.5% of a core; ticker wakes each
// second and does nothing.
const (
	plantQuiet  = "quiet"
	plantBusy   = "busy"
	plantTicker = "ticker"
)

// Each silent figure, read by the run's own sampler from the process
// table, goes red on its planted regression and passes on the quiet
// stand-in: CPU against the target, 0.1% of a core, which a process that
// works 5 ms a second breaks; wake-ups against one a second over the quiet
// one's, which a 1 s ticker breaks. A figure this system's read does not
// give is said, naming why, and its control holds nothing there.
//
// What it costs when this fails: the silent budget's sampler reads a
// figure that moves with nothing, and every limit it holds is noise.
func TestEachSilentFigureRedsItsPlantedRegression(t *testing.T) {
	t.Parallel()
	watched := standIns(t, plantQuiet, plantBusy, plantTicker)
	ctx, cancel := context.WithTimeout(t.Context(), controlWindow+time.Minute)
	defer cancel()
	figs, err := SampleQuiet(ctx, watched, controlWindow, ReadProcess)
	if err != nil {
		t.Fatal(err)
	}
	t.Log("\n" + SilentTable("the controls' stand-ins", figs, nil))

	t.Run(SilentCPU, func(t *testing.T) {
		t.Parallel()
		limits := SilentLimits{SilentCPU: {plantQuiet: {Limit: new(0.1)}, plantBusy: {Limit: new(0.1)}}}
		got := CheckSilent(figs, limits)
		if len(got) != 1 || !strings.HasPrefix(got[0], "busy cpu_core_pct: ") {
			t.Errorf("the CPU figure's control: %q, want the busy stand-in's alone over 0.1%% of a core", got)
		}
	})
	t.Run(SilentWakeups, func(t *testing.T) {
		t.Parallel()
		quiet := figureOf(figs, SilentWakeups, plantQuiet)
		if !quiet.Read {
			t.Logf("wake-ups unread on this system, so the control holds nothing here: %s", quiet.Unread)
			return
		}
		limits := SilentLimits{SilentWakeups: {plantQuiet: {Limit: new(quiet.Value + 0.5)}, plantTicker: {Limit: new(quiet.Value + 0.5)}}}
		got := CheckSilent(figs, limits)
		if len(got) != 1 || !strings.HasPrefix(got[0], "ticker wakeups_per_s: ") {
			t.Errorf("the wake-up figure's control: %q, want the ticker's alone over one a second past the quiet stand-in's", got)
		}
	})
}

// figureOf is figs' figure name of of, the zero Figure where there is none.
func figureOf(figs []Figure, name, of string) Figure {
	for _, f := range figs {
		if f.Name == name && f.Of == of {
			return f
		}
	}
	return Figure{Name: name, Of: of, Unread: "not measured"}
}

// standIns runs a stand-in for each plant, each this test binary again,
// and is them as the sampler watches them, once each has said its pid.
// Each runs until the test ends, which ends it.
func standIns(t *testing.T, plants ...string) []Watched {
	t.Helper()
	dir := isolate.TempDir(t)
	ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), controlWindow+2*time.Minute)
	type ended struct {
		plant string
		code  int
		out   []byte
		err   error
	}
	done := make(chan ended, len(plants))
	for _, p := range plants {
		go func() {
			code, out, err := testkit.Rerun(ctx, 1<<16, p, filepath.Join(dir, p), (controlWindow + 2*time.Minute).String())
			done <- ended{p, code, out, err}
		}()
	}
	t.Cleanup(func() {
		cancel()
		for range plants {
			e := <-done
			if e.err != nil && !errors.Is(e.err, testkit.ErrEnded) || e.err == nil && e.code != 0 {
				t.Errorf("the %s stand-in: exit %d, %v:\n%s", e.plant, e.code, e.err, e.out)
			}
		}
	})
	said, stop := context.WithTimeout(t.Context(), time.Minute)
	defer stop()
	var out []Watched
	for _, p := range plants {
		pid, err := pidOf(said, filepath.Join(dir, p))
		if err != nil {
			t.Fatalf("the %s stand-in said no pid: %v", p, err)
		}
		out = append(out, Watched{Of: p, PID: pid})
	}
	return out
}

// pidOf waits, within ctx, for the pid a stand-in writes to file.
func pidOf(ctx context.Context, file string) (int, error) {
	for {
		if b, err := os.ReadFile(file); err == nil {
			return strconv.Atoi(strings.TrimSpace(string(b)))
		}
		select {
		case <-ctx.Done():
			return 0, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// The stand-in the controls sample, in a process of its own: it writes its
// pid where it was told, then runs its plant until its life ends or it is
// ended. Run by go test, it does nothing.
func TestTheHelperRunsOnlyWhenRerun(t *testing.T) {
	t.Parallel()
	args, child := testkit.Helper()
	if !child {
		return
	}
	if len(args) == 2 && (args[0] == exitSleeper || args[0] == exitParent) {
		if args[0] == exitParent {
			orphanStandIn(t, args[1])
		} else {
			exitStandIn(t, args[1])
		}
		return
	}
	if len(args) != 3 {
		t.Fatalf("the stand-in's arguments: %q, want a plant, a pid file and a life", args)
	}
	life, err := time.ParseDuration(args[2])
	if err != nil {
		t.Fatal(err)
	}
	var tick <-chan time.Time
	if args[0] != plantQuiet {
		tk := time.NewTicker(time.Second)
		defer tk.Stop()
		tick = tk.C
	}
	part := args[1] + ".part"
	if err := os.WriteFile(part, []byte(strconv.Itoa(os.Getpid())+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(part, args[1]); err != nil {
		t.Fatal(err)
	}
	end := time.After(life)
	for {
		select {
		case <-end:
			return
		case <-tick:
			if args[0] == plantBusy {
				if err := work(5 * time.Millisecond); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}

// work keeps a core busy until this process has spent d more of CPU, as
// go-proc reads its own.
func work(d time.Duration) error {
	from, err := proc.OwnCPU()
	for err == nil {
		var now time.Duration
		if now, err = proc.OwnCPU(); now-from >= d {
			return err
		}
	}
	return err
}

// silentOf is whether the run reads figure of of: a process for the CPU and
// the wake-ups, a tool for the calls', and for the rows a table, any name
// the database gives.
func silentOf(figure, of string) bool {
	switch figure {
	case SilentCallsPre, SilentCallsPost:
		return slices.Contains(SilentTools, of)
	case SilentRows:
		return of != ""
	}
	return slices.Contains(silentPrograms(), of)
}
