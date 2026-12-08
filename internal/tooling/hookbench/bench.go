// Command hookbench measures skein's own hook start: how many
// package inits a cold `<binary> hook claude PreToolUse` runs, how long they
// take, its median wall time and its peak memory.
package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/birdtable/go-proc/proc"
)

// Median is the middle of xs, or the mean of the two middle ones; 0 for none.
func Median(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	s := slices.Clone(xs)
	slices.Sort(s)
	n := len(s)
	if n%2 == 1 {
		return s[n/2]
	}
	return (s[n/2-1] + s[n/2]) / 2
}

// P99 is the nearest-rank 99th percentile of xs; 0 for none.
func P99(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	s := slices.Clone(xs)
	slices.Sort(s)
	return s[(len(s)*99+99)/100-1]
}

// Judge holds r's p99 to limit: 0 within it, or when load (the 1-minute average, as text) is
// above cpus and the time says nothing; else 1. A load that can't be read is judged.
func Judge(r Result, limit time.Duration, load string, cpus int) (string, int) {
	lim := float64(limit.Milliseconds())
	if l, err := strconv.ParseFloat(strings.TrimSpace(load), 64); err == nil && l > float64(cpus) {
		return fmt.Sprintf("hook p99     not measured: load %.2f above %d CPUs", l, cpus), 0
	}
	if r.P99MS > lim {
		return fmt.Sprintf("hook p99     %.2f ms, over the %.0f ms budget", r.P99MS, lim), 1
	}
	return fmt.Sprintf("hook p99     %.2f ms, within the %.0f ms budget", r.P99MS, lim), 0
}

// JudgeBest holds r's best start to limit, whatever the load: the fastest of the runs is the one
// a busy machine disturbs least, so a start over the limit in every run is the binary's own.
func JudgeBest(r Result, limit time.Duration) (string, int) {
	lim := float64(limit) / float64(time.Millisecond)
	if r.MinMS > lim {
		return fmt.Sprintf("hook best    %.2f ms of %d runs, over the %.1f ms budget", r.MinMS, r.Runs, lim), 1
	}
	return fmt.Sprintf("hook best    %.2f ms of %d runs, within the %.1f ms budget", r.MinMS, r.Runs, lim), 0
}

// JudgeSize holds the size of the file at bin to limit bytes, naming both.
func JudgeSize(bin string, limit int64) (string, int) {
	fi, err := os.Stat(bin)
	if err != nil {
		return fmt.Sprintf("hook size    unread: %v", err), 1
	}
	if fi.Size() > limit {
		return fmt.Sprintf("hook size    %d bytes, over the %d byte budget (%s)", fi.Size(), limit, bin), 1
	}
	return fmt.Sprintf("hook size    %d bytes, within the %d byte budget", fi.Size(), limit), 0
}

// Result is what Run measured.
type Result struct {
	Runs     int
	Inits    int
	InitMS   float64
	MedianMS float64
	MinMS    float64 // the best of the runs: a loaded runner slows a start, never speeds one
	P99MS    float64
	// PeakKiB is the most memory one run held at once, -1 where none was
	// read, and PeakKind what go-proc counted, which differs by system.
	PeakKiB  int64
	PeakKind string
}

// String is the report, one number to a line.
func (r Result) String() string {
	var b strings.Builder
	fmt.Fprintf(&b, "inits        %d\n", r.Inits)
	fmt.Fprintf(&b, "init ms      %.2f\n", r.InitMS)
	fmt.Fprintf(&b, "median ms    %.2f (of %d runs)\n", r.MedianMS, r.Runs)
	fmt.Fprintf(&b, "best ms      %.2f\n", r.MinMS)
	if r.PeakKiB < 0 {
		fmt.Fprintf(&b, "peak memory  unread on this system\n")
	} else {
		fmt.Fprintf(&b, "peak memory  %.2f MB (%s)\n", float64(r.PeakKiB)/1024, r.PeakKind)
	}
	return b.String()
}

// Run starts bin as `bin hook claude PreToolUse` runs times, cold, with the
// init trace on, each in benchEnv, through go-proc. The count and time of
// inits are the first run's. One run more, untimed, reads the peak memory as
// go-proc counts it on this system: on Linux that run takes a cgroup of its
// own, which a timed start would pay for.
func Run(bin string, runs int, env ...string) (Result, error) {
	if runs < 1 {
		return Result{}, fmt.Errorf("hookbench: runs must be at least 1, got %d", runs)
	}
	path, err := program(bin)
	if err != nil {
		return Result{}, err
	}
	c := proc.Cmd{Path: path, Args: []string{"hook", "claude", "PreToolUse"}, Timeout: runTimeout, MaxOutput: maxOutput,
		Env: append(append(benchEnv(), env...), "GODEBUG=inittrace=1")}
	var walls []float64
	res := Result{Runs: runs, PeakKiB: -1}
	for i := range runs {
		c.Stdin = strings.NewReader("{}")
		t0 := time.Now()
		// The hook fails open; its exit code is not the measure.
		r, err := proc.Run(context.Background(), c)
		walls = append(walls, float64(time.Since(t0).Microseconds())/1000)
		if err != nil && r.Code == -1 {
			return Result{}, fmt.Errorf("hookbench: %s did not run: %w", bin, err)
		}
		if i == 0 {
			in := ParseTrace(string(r.Stderr))
			res.Inits, res.InitMS = len(in), TotalMS(in)
		}
	}
	c.Stdin, c.ReadPeak = strings.NewReader("{}"), true
	if r, err := proc.Run(context.Background(), c); err == nil && r.PeakRead {
		res.PeakKiB, res.PeakKind = r.Peak/1024, string(r.PeakKind)
	}
	res.MedianMS, res.P99MS, res.MinMS = Median(walls), P99(walls), slices.Min(walls)
	return res, nil
}

// runTimeout bounds one start of the hook, and maxOutput what is kept of
// each of its streams: the init trace is a line a package.
const (
	runTimeout = 30 * time.Second
	maxOutput  = 4 << 20
)

// program is bin as go-proc runs it: a path as given, a bare name found in
// PATH, since go-proc looks nothing up.
func program(bin string) (string, error) {
	if strings.ContainsRune(bin, '/') || strings.ContainsRune(bin, filepath.Separator) {
		return bin, nil
	}
	return exec.LookPath(bin)
}

// benchEnv is the environment the timed hook runs in: the person's, without
// what binds a run to a live agent or a lander's git, every SKEIN_ and GIT_
// variable and the Claude session, as the tests' children have it. hookbench
// is a person's tool, not a test, so it has no testkit.Main to clean it.
func benchEnv() []string {
	var out []string
	for _, kv := range os.Environ() { //nolint:forbidigo // cli.config.3: a tool of the repo's, not skein; each variable is filtered here // not a child's environment
		k, _, _ := strings.Cut(kv, "=")
		if !strings.HasPrefix(k, "SKEIN_") && !strings.HasPrefix(k, "GIT_") && k != "CLAUDE_CODE_SESSION_ID" {
			out = append(out, kv)
		}
	}
	return out
}
