package main

// Usage: go run ./internal/tooling/hookbench -bin ./skein [-runs 31] [-p99-max 300ms -load 3.2 -cpus 12]
//
// With -p99-max or -best-max the hook runs in an empty home, and a p99 or a best start over it
// exits 1; -size-max holds the binary's size, in bytes.

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/birdtable/go-proc/proc"
)

func main() {
	os.Exit(run(context.Background(), os.Args[1:], os.Stdout, os.Stderr)) //nolint:forbidigo // the tool's one exit, its two streams and its run's context
}

// run is the tool: 0, or 1 on a run that fails or a p99 over its budget, 2 on bad usage.
func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	f := flag.NewFlagSet("hookbench", flag.ContinueOnError)
	f.SetOutput(stderr)
	bin := f.String("bin", "./skein", "the skein binary to time")
	runs := f.Int("runs", 31, "how many cold starts")
	limit := f.Duration("p99-max", 0, "fail when the p99 is over this")
	bestMax := f.Duration("best-max", 0, "fail when the fastest of the runs is over this")
	sizeMax := f.Int64("size-max", 0, "fail when the binary is over this many bytes")
	load := f.String("load", "", "the 1-minute load; above -cpus the p99 is not judged")
	cpus := f.Int("cpus", runtime.NumCPU(), "the CPUs the load is held against")
	if f.Parse(args) != nil {
		return 2
	}
	r, err := bench(ctx, *bin, *runs, *limit > 0 || *bestMax > 0)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err) //nolint:errcheck // nothing left to tell a failed write to
		return 1
	}
	out, code := r.String(), 0
	if *limit > 0 {
		var line string
		line, code = Judge(r, *limit, *load, *cpus)
		out += line + "\n"
	}
	if *bestMax > 0 {
		line, c := JudgeBest(r, *bestMax)
		out, code = out+line+"\n", max(code, c)
	}
	if *sizeMax > 0 {
		line, c := JudgeSize(*bin, *sizeMax)
		out, code = out+line+"\n", max(code, c)
	}
	if _, err := io.WriteString(stdout, out); err != nil {
		return 1
	}
	return code
}

// bench is Run, in an empty home when emptyHome is set.
func bench(ctx context.Context, bin string, runs int, emptyHome bool) (Result, error) {
	var env []string
	if emptyHome {
		home, err := os.MkdirTemp("", "hookbench-*")
		if err != nil {
			return Result{}, err
		}
		defer func() { _ = os.RemoveAll(home) }() //nolint:errcheck // a temporary home left behind costs nothing
		if env, err = homeIn(home); err != nil {
			return Result{}, err
		}
	}
	return Run(ctx, bin, runs, env...)
}

// homeIn is the variables that place every folder a program on this system
// looks for, its home, its state and its temp folder among them, beneath
// root, each folder made, and Claude's config home at root.
func homeIn(root string) ([]string, error) {
	env := proc.HomeEnv(root)
	for _, kv := range env {
		// HOMEDRIVE and HOMEPATH name the home in two parts, neither a path
		if _, dir, _ := strings.Cut(kv, "="); filepath.IsAbs(dir) {
			if err := os.MkdirAll(dir, 0o700); err != nil {
				return nil, err
			}
		}
	}
	return append(env, "CLAUDE_CONFIG_DIR="+root), nil
}
