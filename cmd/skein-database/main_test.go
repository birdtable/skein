package main

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/birdtable/go-testkit"
)

const (
	// asItself is this test binary's first argument where it is run as
	// skein-database: one started detached is given nothing by its environment.
	asItself = "as-skein-database"
	// stopsAt names, in a child's environment, the step of its start at which
	// skein-database stops for good, once it has printed that step.
	stopsAt = "DATABASE_TEST_STOPS_AT"
)

// TestMain runs a child as the program, and keeps the run's environment out
// of the tests, which have a HOME of their own.
func TestMain(m *testing.M) {
	if at := os.Getenv(stopsAt); at != "" {
		os.Exit(run(context.Background(), options{}, os.Getenv, os.Stderr, func(step string) { //nolint:forbidigo // the child's own stderr
			if step == at {
				fmt.Println(step) //nolint:forbidigo // its parent reads it
				select {}
			}
		}))
	}
	if len(os.Args) > 1 && os.Args[1] == asItself {
		os.Args = append(os.Args[:1], os.Args[2:]...)
		main()
	}
	code, err := testkit.Main(m, testkit.Keep("SKEIN_GOLDEN", "SKEIN_SCREENS", "SKEIN_BENCH", "SKEIN_R7_ROSTER"), testkit.SelfOnPath("skein"))
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}
