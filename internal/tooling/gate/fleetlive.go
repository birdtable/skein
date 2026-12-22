package main

// A fleet live on this machine keeps new-tests off the packages that run an
// Engine of their own: the acceptance suite and every package whose tests
// import enginetest. Ending a test's Engine can end the live one beside it,
// and the hosted run, where no fleet runs, runs them all.

import (
	"errors"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/birdtable/go-files/lock"

	"github.com/birdtable/skein/internal/adapters/dirs"
	kernelspec "github.com/birdtable/skein/internal/kernel/spec"
)

// acceptanceDir and engineTest name the packages that run Engines.
const (
	acceptanceDir = "/internal/tooling/acceptance/"
	engineTest    = "/internal/tooling/acceptance/enginetest"
)

// newTestsLeft is the file new-tests writes what it left out in, which the
// summary says.
const newTestsLeft = "new-tests.left"

// fleetLive is why a fleet counts as live on this machine, "" where none
// does: the Engine's lock is held, or whether it is can't be read.
func fleetLive(getenv func(string) string) string {
	d, err := dirs.ReadHere(getenv)
	if err != nil {
		return "whether an Engine runs is unread (" + err.Error() + ")"
	}
	path := filepath.Join(d.State, kernelspec.EngineLockName)
	_, held, err := lock.Probe(path, path+".note") //nolint:errcheck // the first result is the holder, a Held, which is also an error; err is the failure
	switch {
	case errors.Is(err, fs.ErrNotExist): // no state folder, so no Engine has run
		return ""
	case err != nil:
		return "whether an Engine runs is unread (" + err.Error() + ")"
	case held:
		return "an Engine runs on this machine"
	}
	return ""
}

// hereLive is fleetLive from the helper's own environment.
func hereLive() string {
	return fleetLive(os.Getenv) //nolint:forbidigo // the helper's door: its environment, as stateFolder reads it
}

// runsEngines is whether package pkg's tests may start an Engine. A package
// that can't be read counts as one that may.
func runsEngines(pkg string) bool {
	if strings.Contains("/"+strings.TrimPrefix(pkg, "./")+"/", acceptanceDir) {
		return true
	}
	files, err := filepath.Glob(filepath.Join(filepath.FromSlash(strings.TrimPrefix(pkg, "./")), "*_test.go"))
	if err != nil || len(files) == 0 {
		return true
	}
	return slices.ContainsFunc(files, func(file string) bool {
		f, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.ImportsOnly)
		if err != nil {
			return true
		}
		for _, im := range f.Imports {
			if p, err := strconv.Unquote(im.Path.Value); err != nil || strings.HasSuffix(p, engineTest) {
				return true
			}
		}
		return false
	})
}
