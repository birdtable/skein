package main

// Usage: go run ./internal/tooling/stress -test TestX -pkg ./internal/x/ [-count 10] [-race]
//
// Runs the test count times with every core loaded and prints, last, one line of counts and each
// distinct failure once. Exit 0 when every run passed, 1 when one failed, 4 when one could not be
// read (never counted as a pass), 2 on bad usage. It refuses to start above -max-load unless -force.

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"regexp"
	"runtime"
	"time"

	"github.com/birdtable/go-testkit"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt) //nolint:forbidigo // the program's root: nothing above it
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr)                   //nolint:forbidigo // the tool's two streams
	stop()
	os.Exit(code) //nolint:forbidigo // the tool's one exit, its two streams and its run's context
}

var (
	testName = regexp.MustCompile(`^(Test|Fuzz)[A-Za-z0-9_]*$`)
	pkgName  = regexp.MustCompile(`^\./[A-Za-z0-9_./-]+$`)
)

// run is the tool.
func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	f := flag.NewFlagSet("stress", flag.ContinueOnError)
	f.SetOutput(stderr)
	cfg := Config{Env: testkit.Clean(os.Environ()), //nolint:forbidigo // the run's environment, cleaned, for go test
		MaxOutput: 4 << 20}
	f.StringVar(&cfg.Test, "test", "", "the test, by its whole name")
	f.StringVar(&cfg.Pkg, "pkg", "", "its package, such as ./internal/jobs/")
	f.IntVar(&cfg.Count, "count", 10, "how many runs, 1 to 1000")
	f.BoolVar(&cfg.Race, "race", false, "under the race detector")
	f.StringVar(&cfg.Go, "go", "go", "the program that runs go test")
	f.DurationVar(&cfg.RunTimeout, "run-timeout", 10*time.Minute, "go test's -timeout for one run")
	total := f.Duration("timeout", 2*time.Hour, "the whole hunt; runs not started by then are unread")
	burners := f.Int("burners", runtime.NumCPU(), "busy goroutines, one per CPU by default; 0 loads nothing")
	duty := f.Float64("duty", 1, "the share of each 10 ms a burner is busy, 0 to 1")
	maxLoad := f.Float64("max-load", 8, "refuse to start when the one-minute load is above this")
	force := f.Bool("force", false, "start above -max-load")
	if f.Parse(args) != nil {
		return exitUsage
	}
	say := func(format string, a ...any) { _, _ = fmt.Fprintf(stderr, format+"\n", a...) } //nolint:errcheck // nothing left to tell a failed write to
	switch {
	case !testName.MatchString(cfg.Test):
		say("stress: -test is not a test's whole name")
		return exitUsage
	case !pkgName.MatchString(cfg.Pkg):
		say("stress: -pkg is not a package under ./")
		return exitUsage
	case cfg.Count < 1 || cfg.Count > 1000:
		say("stress: -count is not a whole number from 1 to 1000")
		return exitUsage
	case *duty < 0 || *duty > 1 || *burners < 0:
		say("stress: -duty is 0 to 1 and -burners is not below 0")
		return exitUsage
	}
	if l, err := systemLoad(); err == nil {
		say("stress: load %.1f before the start", l)
		if l > *maxLoad && !*force {
			say("stress: the load is above %.1f, so nothing starts: this machine is shared (-force starts anyway)", *maxLoad)
			return exitUnread
		}
	} else {
		say("stress: the load is unread (%v)", err)
	}
	p, err := program(cfg.Go)
	if err != nil {
		say("stress: %v", err)
		return exitUnread
	}
	cfg.Go = p
	ctx, cancel := context.WithTimeout(ctx, *total)
	defer cancel()
	ctx, stopAll := context.WithCancel(ctx)
	defer stopAll()
	WatchParent(ctx, stopAll, parentPID, time.Second)
	b := Burn(ctx, *burners, *duty)
	res := Hunt(ctx, cfg)
	stopAll()
	b.Wait()
	if _, err := io.WriteString(stdout, res.String()); err != nil {
		return exitUnread
	}
	return res.Code()
}
