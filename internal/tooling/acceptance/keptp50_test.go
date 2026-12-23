package acceptance

import (
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// p50Max is the most the median send from the kept world and the median
// status may take over the roster: the time a person reads as at once.
const p50Max = 200 * time.Millisecond

// p50Runs is how many runs of each command the median is of.
const p50Runs = 21

// The gate member kept-p50: through the binary, over the roster of 31
// agents with the Engine's worker keeping its world, the median of
// p50Runs sends from the kept world and of p50Runs statuses are each
// within p50Max. It runs only with SKEIN_BENCH=1, and SKEIN_BENCH_LOAD,
// "<1-minute load>:<CPUs>", above its CPUs is not measured and says so,
// as hookbench's p99 is not: a busy machine's time is the machine's.
//
// What it costs when this fails: send and status answer in a time a
// person waits on, the fleet's size felt in every command.
func TestKeptAnswersWithinTheirP50(t *testing.T) {
	t.Parallel()
	if os.Getenv("SKEIN_BENCH") != "1" {
		t.Log("kept p50     not measured: it times send and status only with SKEIN_BENCH=1, as the gate member kept-p50 runs it (Taskfile.yml)")
		return
	}
	if line, measured := p50Load(os.Getenv("SKEIN_BENCH_LOAD")); !measured {
		t.Log(line)
		return
	}
	run, _, _ := keptFleet(t)
	for _, args := range [][]string{{"agent", "send", "agent07", "the tests are green", "--dry-run"}, {"fleet", "show"}} {
		took := make([]time.Duration, 0, p50Runs)
		for range p50Runs {
			began := time.Now()
			r := run(args...)
			took = append(took, time.Since(began))
			if args[1] == "send" && !strings.Contains(r.Out(), "as the Engine's worker read it") {
				t.Fatalf("a send with the world kept read it live: exit %d:\n%s", r.Code, r.Out())
			}
		}
		slices.Sort(took)
		p50 := took[len(took)/2]
		if p50 > p50Max {
			t.Errorf("%s p50 %s over %d runs, over the %s budget", strings.Join(args[:2], " "), p50.Round(time.Millisecond), p50Runs, p50Max)
			continue
		}
		t.Logf("%s p50 %s over %d runs, within the %s budget", strings.Join(args[:2], " "), p50.Round(time.Millisecond), p50Runs, p50Max)
	}
}

// p50Load is whether the machine at load, "<1-minute load>:<CPUs>", is
// measured, and what is said where it is not: a load above its CPUs. A
// load that does not read is measured, as hookbench's is.
func p50Load(load string) (string, bool) {
	l, cpus, ok := strings.Cut(load, ":")
	n, err := strconv.Atoi(strings.TrimSpace(cpus))
	f, ferr := strconv.ParseFloat(strings.TrimSpace(l), 64)
	if !ok || err != nil || ferr != nil || f <= float64(n) {
		return "", true
	}
	return fmt.Sprintf("kept p50     not measured: load %.2f above %d CPUs", f, n), false
}

// The load rule, against planted readings: above the CPUs is not
// measured and says so; at or under them, or unread, is.
func TestTheKeptP50IsNotMeasuredAboveTheCPUs(t *testing.T) {
	t.Parallel()
	for load, want := range map[string]bool{"20.5:15": false, "15:15": true, "3.2:15": true, "unread:15": true, "": true} {
		line, measured := p50Load(load)
		if measured != want || (!measured && line != "kept p50     not measured: load 20.50 above 15 CPUs") {
			t.Errorf("load %q: measured %v (%q), want %v", load, measured, line, want)
		}
	}
}
