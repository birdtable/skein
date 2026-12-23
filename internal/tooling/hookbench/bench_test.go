package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-files/appdirs"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

const trace = `init internal/bytealg @0.008 ms, 0 ms clock, 0 bytes, 0 allocs
the hook says something on stderr
init modernc.org/libc @1.5 ms, 3.8 ms clock, 3660000 bytes, 120 allocs
init runtime @0.01 ms, 0.5 ms clock, 16 bytes, 2 allocs
`

func TestTraceCountsInitsAndIgnoresOtherLines(t *testing.T) {
	in := ParseTrace(trace)
	if len(in) != 3 {
		t.Fatalf("inits = %d, want 3: %+v", len(in), in)
	}
	if in[1].Pkg != "modernc.org/libc" || in[1].ClockMS != 3.8 || in[1].Bytes != 3660000 || in[1].Allocs != 120 || in[1].StartMS != 1.5 {
		t.Errorf("second init = %+v", in[1])
	}
	if got := TotalMS(in); got < 4.29 || got > 4.31 {
		t.Errorf("total ms = %v, want 4.3", got)
	}
}

func TestTraceWithOneInitLineRemovedCountsOneFewer(t *testing.T) {
	cut := "init internal/bytealg @0.008 ms, 0 ms clock, 0 bytes, 0 allocs\n"
	if got := len(ParseTrace(trace[len(cut):])); got != 2 {
		t.Errorf("inits = %d, want 2", got)
	}
}

func TestMedianAndPeakOverFixedLists(t *testing.T) {
	if got := Median([]float64{9, 1, 100, 3, 5}); got != 5 {
		t.Errorf("odd median = %v, want 5", got)
	}
	if got := Median([]float64{1, 2, 3, 100}); got != 2.5 {
		t.Errorf("even median = %v, want 2.5", got)
	}
	// One slow outlier moves a mean and leaves a median.
	if got := Median([]float64{1, 1, 1, 1, 1000}); got != 1 {
		t.Errorf("median with outlier = %v, want 1", got)
	}
	if got := Median(nil); got != 0 {
		t.Errorf("empty median = %v, want 0", got)
	}
}

// The empty home holds every folder skein looks for on this system, each made
// before the hook starts, and Claude's config home.
//
// What it costs when this fails: the bench times a hook that reads the
// person's own folders, or asks their running Engine.
func TestTheEmptyHomeHoldsEveryFolderSkeinReads(t *testing.T) {
	t.Parallel()
	root := isolate.TempDir(t)
	env, err := homeIn(root)
	if err != nil {
		t.Fatal(err)
	}
	vars := map[string]string{}
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		vars[k] = v
	}
	from, err := appdirs.Sources(appdirs.XDG)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{appdirs.HomeVar, from.Config, from.State, from.Cache, from.Run, from.Data, "CLAUDE_CONFIG_DIR"} {
		dir := vars[k]
		if rel, err := filepath.Rel(root, dir); err != nil || !filepath.IsLocal(rel) {
			t.Errorf("%s is %q, want a folder in %s", k, dir, root)
		}
		if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
			t.Errorf("%s names %q, which was not made: %v", k, dir, err)
		}
	}
}

func TestRunRefusesNoRuns(t *testing.T) {
	if _, err := Run(t.Context(), "x", 0); err == nil {
		t.Error("Run with 0 runs gave no error")
	}
}

// A system that reports no peak memory says so; it never prints 0 MB.
func TestAnUnreadPeakIsSaidUnread(t *testing.T) {
	if got := (Result{PeakKiB: -1}).String(); !strings.Contains(got, "peak memory  unread") {
		t.Errorf("an unread peak printed %q", got)
	}
}

// The hook's p99 is held to its budget, and a loaded machine's time is not judged.
func TestTheP99IsJudgedUnlessTheLoadIsAboveTheCPUs(t *testing.T) {
	t.Parallel()
	xs := make([]float64, 101)
	for i := range xs {
		xs[i] = float64(i + 1)
	}
	if got := P99(xs); got != 100 {
		t.Errorf("p99 of 1..101 = %v, want 100", got)
	}
	for _, c := range []struct {
		p99  float64
		load string
		code int
		says string
	}{
		{299, "1.00", 0, "within"},
		{301, "1.00", 1, "over"},
		{301, "unread", 1, "over"},
		{301, "9.50", 0, "not measured: load"},
	} {
		line, code := Judge(Result{P99MS: c.p99}, 300*time.Millisecond, c.load, 8)
		if code != c.code || !strings.Contains(line, c.says) {
			t.Errorf("p99 %v at load %s: %d %q, want %d and %q", c.p99, c.load, code, line, c.code, c.says)
		}
	}
}

// The best start is judged whatever the load, and a start over the limit in every run is red.
func TestTheBestStartIsJudgedAtAnyLoad(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		best float64
		code int
		says string
	}{{3.2, 0, "within"}, {50, 0, "within"}, {50.5, 1, "over"}, {120, 1, "over"}} {
		line, code := JudgeBest(Result{MinMS: c.best, Runs: 21}, 50*time.Millisecond)
		if code != c.code || !strings.Contains(line, c.says) {
			t.Errorf("best %v: %d %q, want %d and %q", c.best, code, line, c.code, c.says)
		}
	}
}

// The binary's size is held to its budget, and the line names the size and the limit.
func TestTheSizeIsJudgedAndNamed(t *testing.T) {
	t.Parallel()
	bin := isolate.TempDir(t) + "/skein"
	if err := os.WriteFile(bin, make([]byte, 1000), 0o600); err != nil {
		t.Fatal(err)
	}
	if line, code := JudgeSize(bin, 1000); code != 0 || !strings.Contains(line, "within") {
		t.Errorf("1000 bytes at 1000: %d %q", code, line)
	}
	if line, code := JudgeSize(bin, 999); code != 1 || !strings.Contains(line, "1000 bytes, over the 999 byte budget") {
		t.Errorf("1000 bytes at 999: %d %q", code, line)
	}
	if _, code := JudgeSize(bin+"x", 999); code != 1 {
		t.Errorf("a missing binary was judged %d, want 1", code)
	}
}
