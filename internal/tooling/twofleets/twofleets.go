// Package twofleets holds an adapter to running a fleet's program in that
// fleet's environment and folder, where one process works for two fleets. A
// test that imports it is its own stand-in: started with the variable Says,
// the test binary prints that variable and its folder, and ends.
package twofleets

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/environ"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// Says is the variable a stand-in prints, each fleet's its own.
const Says = "SKEIN_TWO_FLEETS_SAYS"

func init() { //nolint:gochecknoinits // before the package's TestMain, which takes the run's variables away
	if v := os.Getenv(Says); v != "" { //nolint:forbidigo // the stand-in's own environment, what the test reads
		wd, err := os.Getwd()
		fmt.Printf("says %s\nin %s %v\n", v, wd, err) //nolint:forbidigo // the stand-in's answer
		os.Exit(0)                                    //nolint:forbidigo // a stand-in's end
	}
}

// Check runs the adapter's program through run for two fleets, turn about,
// each with this test binary as the program its variable switch names, and
// fails where one started with the other's environment or folder, or where
// work that carries no fleet's started one at all.
func Check(t *testing.T, programVar string, run func(context.Context) ([]byte, error)) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(programVar, exe) // the process's own is the stand-in too, and says it is the process's
	t.Setenv(Says, "the process's own")
	const one, other = "acme", "tidy"
	dirs := map[string]string{one: isolate.TempDir(t), other: isolate.TempDir(t)}
	for _, fleet := range []string{one, other, one} {
		vars := append(os.Environ(), programVar+"="+exe, Says+"="+fleet) //nolint:forbidigo // the test's own, with the fleet's over it
		out, err := run(environ.With(t.Context(), dirs[fleet], vars))
		if err != nil {
			t.Fatalf("%s: %v", fleet, err)
		}
		if got := string(out); !strings.Contains(got, "says "+fleet+"\n") || !strings.Contains(got, "in "+dirs[fleet]+" ") {
			t.Errorf("%s's program says:\n%swant its own variable, and folder %s", fleet, got, dirs[fleet])
		}
	}
	defer environ.MustBeCarried()()
	if out, err := run(t.Context()); !errors.Is(err, environ.ErrNotCarried) {
		t.Errorf("a program started for no fleet, in the process's own environment: %s, %v", out, err)
	}
}
