package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/go-testkit"
)

// TestMain keeps the run's environment out of the tests: only make's switches pass, and the tests
// have a HOME of their own. Run with `test` as its first argument, this binary is the stand-in for
// go: what it prints is chosen by the package it is handed (fakeGo), never a real test run.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "test" {
		os.Exit(fakeGo(os.Args[len(os.Args)-1]))
	}
	code, err := testkit.Main(m, testkit.Keep("STRESS_FAKE_DIR"))
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}

// fakeGo answers as go test would for the package: ./pass and ./fail, ./flaky failing every other
// call, ./two failing with two different messages, ./notest, ./nobuild and ./hang.
func fakeGo(pkg string) int {
	n := 0
	if dir := os.Getenv("STRESS_FAKE_DIR"); dir != "" {
		ents, _ := os.ReadDir(dir)
		n = len(ents)
		_ = os.WriteFile(filepath.Join(dir, fmt.Sprint(n)), nil, 0o600)
	}
	fail := func(msg string) int {
		say(fmt.Sprintf("--- FAIL: TestX (0.01s)\n    x_test.go:12: %s\nFAIL\nFAIL\texample.com/x\t0.02s\n", msg))
		return 1
	}
	switch pkg {
	case "./pass":
		say("ok  \texample.com/x\t0.01s" + "\n")
	case "./fail":
		return fail("the queue is empty")
	case "./flaky":
		if n%2 == 1 {
			return fail("the queue is empty")
		}
		say("ok  \texample.com/x\t0.01s" + "\n")
	case "./two":
		return fail([]string{"first", "second", "first"}[n%3])
	case "./notest":
		say("ok  \texample.com/x\t0.01s [no tests to run]" + "\n")
	case "./nobuild":
		say("FAIL\texample.com/x [build failed]" + "\n")
		return 1
	case "./hang":
		select {}
	}
	return 0
}

// say is the stand-in's output: what go test would print.
func say(s string) {
	_, _ = os.Stdout.WriteString(s) //nolint:forbidigo // the stand-in prints as go test does
}
