package perf

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"
)

// hooksOfATest is a hooks.json with each shape of entry a plugin has.
const hooksOfATest = `{"hooks": {
	"PreToolUse": [
		{"matcher": "^(Read|Edit)$", "hooks": [{"type": "command", "command": "acme/skein", "args": ["hook", "claude", "PreToolUse"], "timeout": 5}]},
		{"matcher": "Bash", "hooks": [{"type": "command", "command": "acme/skein", "args": ["hook", "claude", "PreToolUse", "gate"]}]}],
	"Stop": [{"hooks": [
		{"type": "command", "command": "acme/skein", "args": ["hook", "claude", "Stop"]},
		{"type": "command", "command": "acme/skein", "args": ["hook", "claude", "Stop", "wait"], "asyncRewake": true},
		{"type": "http", "url": "http://127.0.0.1:1/hook"}]}]}}`

// The started budget starts for an event the processes hooks.json names and
// no other: the entry whose matcher takes the tool, with its own program and
// arguments, each wait told from a hook the session waits for, and nothing
// for an entry the session asks over http.
//
// What it costs when this fails: the budget measures a command line no
// session runs, and a cheaper or dearer hook changes no figure.
func TestAnEventStartsWhatHooksJSONNames(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		event, tool string
		want        []string
	}{
		{"PreToolUse", "Read", []string{"acme/skein hook claude PreToolUse"}},
		{"PreToolUse", "Bash", []string{"acme/skein hook claude PreToolUse gate"}},
		{"PreToolUse", "Write", nil},
		{"Stop", "", []string{"acme/skein hook claude Stop", "acme/skein hook claude Stop wait beside"}},
		{"SessionStart", "", nil},
	} {
		entries, err := EntriesFor([]byte(hooksOfATest), c.event, c.tool)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, e := range entries {
			line := e.Program + " " + strings.Join(e.Args, " ")
			if e.Async {
				line += " beside"
			}
			got = append(got, line)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s %s starts %q, want %q", c.event, c.tool, got, c.want)
		}
	}
	if _, err := EntriesFor([]byte("{"), "Stop", ""); err == nil {
		t.Error("a hooks.json that is not JSON starts nothing and says nothing")
	}
}

// The sum of everything skein runs is the sum of each part, and a part that
// was not read, or is not there, leaves it unread with that part's name.
//
// What it costs when this fails: a part that could not be read drops out of
// the sum, and the sum falls as if something had been saved (R5).
func TestASumWithAPartUnreadIsUnread(t *testing.T) {
	t.Parallel()
	figs := []Figure{
		{Name: SilentCPU, Of: "engine", Value: 4, Read: true},
		CPUFigure(StartedHooks, 90*time.Second, 10*time.Minute),
		{Name: SilentMemory, Of: "engine", Value: 60, Read: true},
		{Name: SilentMemory, Of: StartedWaits, Unread: "process 7: gone"},
	}
	if f := SumFigure(SilentCPU, StartedTogether, figs, "engine", StartedHooks); !f.Read || f.Value != 19 {
		t.Errorf("4 %% and 90 s of 10 minutes: %+v, want 19 %% of a core", f)
	}
	if f := SumFigure(SilentMemory, StartedTogether, figs, "engine", StartedWaits); f.Read || !strings.Contains(f.Unread, "waits: process 7: gone") {
		t.Errorf("a sum with an unread part: %+v", f)
	}
	if f := SumFigure(SilentCPU, StartedTogether, figs, "engine", "database"); f.Read || !strings.Contains(f.Unread, "database was not measured") {
		t.Errorf("a sum with a part missing: %+v", f)
	}
	if f := CPUFigure(StartedHooks, time.Second, 0); f.Read {
		t.Errorf("a window of no time: %+v", f)
	}
}

// A call over a second behind its time is late, one is over the limit, and a
// window that timed none has the figure unread.
//
// What it costs when this fails: a runner that did not keep up starts fewer
// hooks than a fleet does, and its low figures pass.
func TestALateCallIsOverTheLimit(t *testing.T) {
	t.Parallel()
	limits, err := ReadStartedLimits()
	if err != nil {
		t.Fatal(err)
	}
	late := SilentLimits{StartedLate: limits.Busy[StartedLate]}
	for _, c := range []struct {
		behind []time.Duration
		broken int
	}{
		{[]time.Duration{-time.Second, 0, time.Second}, 0},
		{[]time.Duration{0, 1100 * time.Millisecond}, 1},
		{nil, 1},
	} {
		if got := CheckSilent([]Figure{LateFigure(c.behind)}, late); len(got) != c.broken {
			t.Errorf("calls %v behind break %q, want %d", c.behind, got, c.broken)
		}
	}
	if got := CheckSilent(nil, late); len(got) != 1 {
		t.Errorf("a run with no such figure breaks %q, want its limit", got)
	}
}

// The hooks' figures are the times 95 and 99 in 100 of them end within,
// whatever order they ended in: the one slowest of a hundred breaks neither,
// two break the second, six both; and a window in which none ended has both
// unread, each over its limit.
//
// What it costs when this fails: a tool call in fifty waits seconds for its
// hook, and the run is green.
func TestTheSlowestHooksAreOverTheLimit(t *testing.T) {
	t.Parallel()
	limits, err := ReadStartedLimits()
	if err != nil {
		t.Fatal(err)
	}
	both := SilentLimits{StartedP95: limits.Busy[StartedP95], StartedP99: limits.Busy[StartedP99]}
	hooks := func(slow int) []time.Duration {
		took := slices.Repeat([]time.Duration{6 * time.Millisecond}, 100)
		for i := range slow {
			took[i] = 3 * time.Second
		}
		return took
	}
	for _, c := range []struct {
		took     []time.Duration
		p95, p99 float64
		broken   int
	}{{hooks(1), 6, 6, 0}, {hooks(2), 6, 3000, 1}, {hooks(6), 3000, 3000, 2}, {nil, 0, 0, 2}} {
		figs := TookFigures(c.took)
		for i, want := range []float64{c.p95, c.p99} {
			if f := figs[i]; f.Value != want || f.Read != (c.took != nil) {
				t.Errorf("%d hooks: %+v, want %v ms", len(c.took), f, want)
			}
		}
		if got := CheckSilent(figs, both); len(got) != c.broken {
			t.Errorf("a p95 of %v ms and a p99 of %v break %q, want %d", c.p95, c.p99, got, c.broken)
		}
	}
	if got := CheckSilent(nil, both); len(got) != 2 {
		t.Errorf("a run with no such figures breaks %q, want both limits", got)
	}
}

// A window's memory is the mean of its reads, and one read that failed
// leaves the figure unread, whichever read it was.
//
// What it costs when this fails: a failed read counts as 0 MB and pulls the
// mean down.
func TestAMeanWithAReadMissingIsUnread(t *testing.T) {
	t.Parallel()
	read := func(engine float64, waits Figure) []Figure {
		waits.Name, waits.Of = SilentMemory, StartedWaits
		return []Figure{{Name: SilentMemory, Of: "engine", Value: engine, Read: true}, waits}
	}
	got := MeanFigures([][]Figure{read(50, Figure{Value: 10, Read: true}), read(70, Figure{Unread: "refused"}), read(90, Figure{Value: 10, Read: true})})
	if !got[0].Read || got[0].Value != 70 {
		t.Errorf("50, 70 and 90 MB: %+v, want 70", got[0])
	}
	if got[1].Read || got[1].Value != 0 || got[1].Unread != "refused" {
		t.Errorf("a mean with a failed read: %+v, want it unread", got[1])
	}
	if MeanFigures(nil) != nil {
		t.Error("no read has a mean")
	}
}

// A made-up session's transcript is lines of JSON of about 37 KB a call, as
// real ones are, each with its session and its time, and one seed writes the
// same one again.
//
// What it costs when this fails: the started budget's transcripts are small,
// and an Engine that keeps every one it read costs nothing in it.
func TestATalkIsAsLargeAsARealOne(t *testing.T) {
	t.Parallel()
	write := func() string {
		var b strings.Builder
		k := NewTalk("s1", "/work", 7)
		for i := range 48 {
			if err := k.Call(&b, Epoch().Add(time.Duration(i)*time.Minute)); err != nil {
				t.Fatal(err)
			}
		}
		return b.String()
	}
	got := write()
	if each := len(got) / 48; each < 30_000 || each > 45_000 {
		t.Errorf("a call takes %d bytes of the transcript, want about 37,000", each)
	}
	if got != write() {
		t.Error("one seed wrote two transcripts")
	}
	for l := range strings.Lines(got) {
		var line struct{ SessionID, Timestamp string }
		if err := json.Unmarshal([]byte(l), &line); err != nil || line.SessionID != "s1" || line.Timestamp == "" {
			t.Fatalf("a line with no session or no time (%v): %.200s", err, l)
		}
	}
}

// Each part the started budget reads has a limit in the window it costs
// anything in, CPU by the runner's model and memory the same on any, and so
// has the sum of them; and no limit names a figure the run does not measure.
//
// What it costs when this fails: a part's cost grows under a green run that
// prints it, or a misspelled limit holds nothing.
func TestTheStartedLimitsHoldEachPart(t *testing.T) {
	t.Parallel()
	limits, err := ReadStartedLimits()
	if err != nil {
		t.Fatal(err)
	}
	stays := []string{"engine", "database", StartedWaits, StartedTogether}
	started := []string{StartedHooks, StartedJobs, StartedShows}
	isWaits := func(of string) bool { return of == StartedWaits } // at rest they took no CPU the system counted, and the sum holds them
	for _, w := range []struct {
		name   string
		limits SilentLimits
		cpu    []string
	}{{"busy", limits.Busy, slices.Concat(stays, started)}, {"rest", limits.Rest, slices.DeleteFunc(slices.Clone(stays), isWaits)}} {
		want := map[string][]string{SilentCPU: w.cpu, SilentWakeups: silentPrograms(), SilentMemory: stays}
		if w.name == "busy" {
			for _, figure := range []string{StartedLate, StartedP95, StartedP99} {
				want[figure] = []string{StartedHooks}
			}
		}
		for figure, parts := range want {
			for _, of := range parts {
				if l := w.limits[figure][of]; l.Limit == nil && len(l.ByCPU) == 0 {
					t.Errorf("started.json holds no limit for %s of %s, %s", figure, of, w.name)
				}
			}
		}
		for figure, by := range w.limits {
			for of, l := range by {
				if !slices.Contains(want[figure], of) {
					t.Errorf("started.json holds %s of %q, %s, which the run does not read", figure, of, w.name)
				}
				if l.Limit != nil && (*l.Limit <= 0) != (figure == StartedLate) || (figure == SilentCPU) != (l.Limit == nil) {
					t.Errorf("started.json holds %s of %s, %s, to %+v: CPU is by the runner's model, late calls 0, anything else one number over 0", figure, of, w.name, l)
				}
				for cpu, most := range l.ByCPU {
					if cpu != strings.TrimSpace(cpu) || cpu == "" || most <= 0 {
						t.Errorf("started.json holds %s of %s, %s, to %v on the CPU %q, which no run's line names, or which holds nothing", figure, of, w.name, most, cpu)
					}
				}
			}
		}
	}
}

// The started limits are under what v0.8.1 measured for each fault the
// budget is there to find: a job's start that read a week of runs, a
// scheduled check asked about again each round, transcripts kept whole, and
// hooks and waits that each ran the whole of skein. The readings are
// v0.8.1's on a hosted runner, beside the release that mended them. The
// two of the hooks' time are the lowest readings of v0.7.0, and of the runs
// whose hooks still waited behind the facts of a round's transcripts.
//
// What it costs when this fails: a limit was raised past a fault a release
// shipped with, and the next one like it passes.
func TestTheStartedLimitsGoRedOnEachFaultOfV081(t *testing.T) {
	t.Parallel()
	limits, err := ReadStartedLimits()
	if err != nil {
		t.Fatal(err)
	}
	const cpu = "AMD EPYC 7763 64-Core Processor"
	busy, rest := limits.Busy.On(cpu), limits.Rest.On(cpu)
	for _, c := range []struct {
		fault, figure, of string
		limits            SilentLimits
		value             float64
	}{
		{"a job's start reads a week of runs", SilentCPU, StartedJobs, busy, 6.924},
		{"a check is asked about each round", SilentCPU, "database", rest, 2.64},
		{"transcripts are kept whole", SilentMemory, "engine", busy, 176.4},
		{"a hook runs the whole of skein", SilentCPU, StartedHooks, busy, 38.44},
		{"a wait runs the whole of skein", SilentMemory, StartedWaits, rest, 416.1},
		{"most hooks are slower than v0.7.0's", StartedP95, StartedHooks, busy, 54},
		{"a hook waits behind the transcripts' facts", StartedP99, StartedHooks, busy, 604},
	} {
		l := SilentLimits{c.figure: {c.of: c.limits[c.figure][c.of]}}
		if broken := CheckSilent([]Figure{{Name: c.figure, Of: c.of, Value: c.value, Read: true}}, l); len(broken) != 1 {
			t.Errorf("%s: %s of %s at %v breaks %q, want its limit", c.fault, c.figure, c.of, c.value, broken)
		}
	}
}
