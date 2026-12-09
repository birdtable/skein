package main

// The hunt: the named test run count times under load, each run read for pass, fail or unread.

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/birdtable/go-proc/load"
	"github.com/birdtable/go-proc/proc"
)

// Exit codes: 0 every run passed, 1 a run failed, 2 bad usage, 4 a run could not be read.
const (
	exitFail   = 1
	exitUsage  = 2
	exitUnread = 4
)

// Config is one hunt.
type Config struct {
	Test, Pkg string
	Count     int
	Race      bool
	// Go is the program that runs the tests, go.
	Go string
	// RunTimeout is go test's -timeout for one run, and MaxOutput what is kept of its streams.
	RunTimeout time.Duration
	MaxOutput  int
	// Env is the environment the program is given.
	Env []string
	// Load reads the one-minute load; a nil Load reads the system's.
	Load func() (float64, error)
}

// Result is what a hunt found.
type Result struct {
	Test, Pkg        string
	Count            int
	Pass, Fail       int
	Unread           int
	UnreadWhy        []string
	LoadMin, LoadMax float64
	LoadRead         bool
	Failures         map[string]int
}

// Hunt runs the test cfg.Count times, one after another, past every failure. A run the context
// ended, or whose output says neither pass nor fail, is unread and never a pass.
func Hunt(ctx context.Context, cfg Config) Result {
	r := Result{Test: cfg.Test, Pkg: cfg.Pkg, Count: cfg.Count, Failures: map[string]int{}}
	read := cfg.Load
	if read == nil {
		read = systemLoad
	}
	sample := func() {
		if l, err := read(); err == nil {
			if !r.LoadRead || l < r.LoadMin {
				r.LoadMin = l
			}
			if !r.LoadRead || l > r.LoadMax {
				r.LoadMax = l
			}
			r.LoadRead = true
		}
	}
	sample()
	args := []string{"test", "-run", "^" + cfg.Test + "$", "-count=1", "-timeout", cfg.RunTimeout.String()}
	if cfg.Race {
		args = append(args, "-race")
	}
	args = append(args, cfg.Pkg)
	path := cfg.Go
	c := proc.Cmd{Path: path, Args: args, Env: cfg.Env, MaxOutput: cfg.MaxOutput, Timeout: cfg.RunTimeout + time.Minute}
	for i := range cfg.Count {
		if ctx.Err() != nil {
			r.Unread += cfg.Count - i
			r.UnreadWhy = append(r.UnreadWhy, fmt.Sprintf("%d runs not started: the hunt's time ran out or it was stopped", cfg.Count-i))
			break
		}
		res, err := proc.Run(ctx, c)
		sample()
		out := string(res.Stdout) + string(res.Stderr)
		switch v, msg := Judge(res.Code, err, out); v {
		case Passed:
			r.Pass++
		case Failed:
			r.Fail++
			r.Failures[msg]++
		default:
			r.Unread++
			r.UnreadWhy = append(r.UnreadWhy, fmt.Sprintf("run %d: %s", i+1, msg))
		}
	}
	return r
}

// systemLoad is the system's one-minute load average.
func systemLoad() (float64, error) {
	l, err := load.Read()
	return l.One, err
}

// A Verdict is one run's reading.
type Verdict int

// The three readings of a run.
const (
	Passed Verdict = iota
	Failed
	NotRead
)

var (
	failLine = regexp.MustCompile(`(?m)^\s*--- FAIL: `)
	msgLine  = regexp.MustCompile(`(?m)^\s+\S+\.go:\d+: (.*)$`)
	panicRe  = regexp.MustCompile(`(?m)^panic: (.*)$`)
	raceRe   = regexp.MustCompile(`(?m)^WARNING: DATA RACE`)
	okLine   = regexp.MustCompile(`(?m)^ok\s`)
	tookRe   = regexp.MustCompile(`\s*\(?\d+\.\d+s\)?`)
)

// Judge reads one go test run: its exit code, the error proc gave and its output. A pass is exit 0
// with go test's ok line; a failure names the first message the test printed, or its panic or race;
// anything else, a build that failed, a test that does not exist, a program that did not run, is
// not read, and says why.
func Judge(code int, err error, out string) (Verdict, string) {
	switch {
	case code == 0 && err == nil && strings.Contains(out, "no tests to run"):
		return NotRead, "no such test in the package"
	case code == 0 && err == nil && okLine.MatchString(out):
		return Passed, ""
	case code == 0 && err == nil:
		return NotRead, "exit 0 without go test's ok line"
	case strings.Contains(out, "[build failed]") || strings.Contains(out, "[setup failed]"):
		return NotRead, "the package did not build"
	case failLine.MatchString(out) || panicRe.MatchString(out) || raceRe.MatchString(out):
		return Failed, message(out)
	case code == -1 || err != nil && code == 0:
		return NotRead, fmt.Sprintf("go test did not run or was ended: %v", err)
	}
	return NotRead, fmt.Sprintf("exit %d with no failing test in the output", code)
}

// message is the failure's one line: the test's first message, else the panic, else the race.
func message(out string) string {
	var m string
	switch {
	case msgLine.MatchString(out):
		m = msgLine.FindStringSubmatch(out)[1]
	case panicRe.MatchString(out):
		m = "panic: " + panicRe.FindStringSubmatch(out)[1]
	case raceRe.MatchString(out):
		m = "WARNING: DATA RACE"
	default:
		m = "failed with no message"
	}
	m = strings.TrimSpace(tookRe.ReplaceAllString(m, ""))
	if len(m) > 200 {
		m = m[:200] + "…"
	}
	return m
}

// Code is the hunt's exit code: 4 when a run was not read, never a pass, else 1 when one failed.
func (r Result) Code() int {
	switch {
	case r.Unread > 0:
		return exitUnread
	case r.Fail > 0:
		return exitFail
	}
	return 0
}

// String is the report: the counts line, then each distinct failure once with how many runs hit it,
// then why a run was not read.
func (r Result) String() string {
	var b strings.Builder
	l := "unread"
	if r.LoadRead {
		l = fmt.Sprintf("%.1f-%.1f", r.LoadMin, r.LoadMax)
	}
	fmt.Fprintf(&b, "stress %s %s: pass %d, fail %d of %d, load %s", r.Test, r.Pkg, r.Pass, r.Fail, r.Count, l)
	if r.Unread > 0 {
		fmt.Fprintf(&b, ", unread %d", r.Unread)
	}
	b.WriteString("\n")
	msgs := make([]string, 0, len(r.Failures))
	for m := range r.Failures {
		msgs = append(msgs, m)
	}
	sort.Slice(msgs, func(i, j int) bool {
		if r.Failures[msgs[i]] != r.Failures[msgs[j]] {
			return r.Failures[msgs[i]] > r.Failures[msgs[j]]
		}
		return msgs[i] < msgs[j]
	})
	for _, m := range msgs {
		fmt.Fprintf(&b, "  %d× %s\n", r.Failures[m], m)
	}
	for _, w := range r.UnreadWhy {
		fmt.Fprintf(&b, "  unread: %s\n", w)
	}
	return b.String()
}

// program is name as go-proc runs it: a path as given, a bare name found in PATH, since go-proc
// looks nothing up.
func program(name string) (string, error) {
	if strings.ContainsRune(name, '/') || strings.ContainsRune(name, filepath.Separator) {
		return name, nil
	}
	return exec.LookPath(name)
}
