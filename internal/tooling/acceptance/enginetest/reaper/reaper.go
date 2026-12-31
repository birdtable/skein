// Package reaper ends what a test run leaves running: skein engine start puts
// the Engine out of the test's process tree, so neither a kill of the test
// binary nor its time limit reaches it. What is the run's own is told by
// where its program is, testkit's temp folder for the run, so an Engine a
// restart or fleet init started is found with the rest.
package reaper

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	gp "github.com/birdtable/go-proc/proc"
	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/tooling/standin"
)

// Program is the reaper's main package, built once for the process.
var Program = testkit.Build("internal/tooling/acceptance/enginetest/reaper/program") //nolint:gochecknoglobals // one build per process

// ownFolder is how the folder testkit's Main makes for a run is named.
const ownFolder = "testkit-"

// Start starts the reaper on this process and the temp folder testkit's Main
// gave it, in a session of its own, so what ends this process and its group
// leaves the reaper to do its work. stop ends what runs from the folder now
// and then the reaper: a TestMain calls it once its tests have run, before
// Main removes the folder, which on Windows a running program holds.
func Start() (stop func() error, err error) {
	folder := os.TempDir()
	if !strings.HasPrefix(filepath.Base(filepath.Dir(folder)), ownFolder) {
		return nil, fmt.Errorf("%s is not a folder testkit's Main made, so nothing in it is taken for this run's", folder)
	}
	program := Program.Path()
	if program == "" {
		return nil, errors.New(Program.Run().Stderr)
	}
	tree, err := gp.Start(gp.Detached{Path: program, Args: []string{strconv.Itoa(os.Getpid()), folder}, Env: testkit.Clean(os.Environ()), Breakaway: true}) //nolint:forbidigo // cli.config.3: handed on to the reaper, none of it read
	if err != nil {
		return nil, fmt.Errorf("the reaper: %w", err)
	}
	self := standin.Note(tree.Leader.Pid())
	return func() error {
		_, swept := Sweep(folder, self.PID)
		_, ended := endNoted(self, program, self.End, time.Second)
		_, _ = tree.Leader.Wait() //nolint:errcheck // ended above, or its end said why not
		return errors.Join(swept, ended)
	}, nil
}

// Watch waits until the process pid ends, then ends what runs from folder.
func Watch(pid int, folder string) error {
	// Read while the folder is there: the run removes it as it ends.
	names := names(folder)
	for parent := standin.Note(pid); !parent.Gone(); {
		time.Sleep(200 * time.Millisecond)
	}
	_, err := sweep(names, os.Getpid())
	return err
}

// Sweep ends every process whose program is in folder, but the caller and but,
// each with its tree, and is their pids.
func Sweep(folder string, but int) ([]int, error) {
	return sweep(names(folder), but)
}

// names is folder as a program in it may be named: as given, and with its
// links followed.
func names(folder string) []string {
	out := []string{folder + string(filepath.Separator)}
	if followed, err := filepath.EvalSymlinks(folder); err == nil && followed != folder {
		out = append(out, followed+string(filepath.Separator))
	}
	return out
}

func sweep(folders []string, but int) ([]int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second) //nolint:forbidigo // the run is over: no caller's context is left
	defer cancel()
	lines, err := gp.CmdlinesContext(ctx) // a listing cut short still names what it read
	var ended []int
	for _, l := range lines {
		if l.Pid == os.Getpid() || l.Pid == but || len(l.Argv) == 0 || !in(folders, l.Argv[0]) {
			continue
		}
		n := standin.Note(l.Pid)
		end, endErr := endNoted(n, l.Argv[0], n.End, 5*time.Second)
		if len(end.Signalled) > 0 {
			ended = append(ended, l.Pid)
		}
		err = errors.Join(err, endErr)
	}
	return ended, err
}

// endNoted ends n, which runs program, by end. An End can find the process
// gone since it was looked at, as an Engine's worker goes with its tree: that
// is no failure where n is gone within grace.
func endNoted(n standin.Noted, program string, end func(time.Duration) (gp.TreeEnd, error), grace time.Duration) (gp.TreeEnd, error) {
	done, err := end(grace)
	if !errors.Is(err, gp.ErrStale) && !errors.Is(err, gp.ErrNoProcess) {
		return done, err
	}
	for until := time.Now().Add(grace); !n.Gone(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(until) {
			return done, fmt.Errorf("pid %d, %s, is still there: %w", n.PID, program, err)
		}
	}
	return done, nil
}

func in(folders []string, program string) bool {
	for _, f := range folders {
		if strings.HasPrefix(program, f) {
			return true
		}
	}
	return false
}
