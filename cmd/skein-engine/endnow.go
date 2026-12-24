package main

import (
	"os"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// flushLog writes out what the day log still holds; main sets it.
var flushLog = func() {} //nolint:gochecknoglobals // the day log is the process's, taken in main

// flushLimit is how long endNow gives the day log: its stop waits for the end
// of a pipe, which a child that inherited it can hold open for good.
const flushLimit = time.Second

// exitLimit is how long an exit has before the process is killed all the same.
const exitLimit = time.Second

// abandons is how a run that by started ends past its limit.
func abandons(by string) func(asked bool) {
	return func(asked bool) { endNow(cleanly(by, asked), os.Exit, killed) }
}

// cleanly is whether a run that by started, given up on, ends with exit code 0:
// where its login unit started it and its end was asked for, since the unit
// starts it again after any other end.
func cleanly(by string, asked bool) bool { return asked && by == spec.EngineStartedByService }

// endNow ends this process where a database's close has not returned, and
// does not return. It kills the process (TerminateProcess on Windows), since
// an exit on Windows runs each DLL's detach code, which can wait on DuckDB's
// threads. A clean end exits 0 instead: on Linux and macOS Go's exit runs no C
// exit code, so nothing there waits. The kill after exitLimit is for an exit
// that is held all the same. The kernel lets the Engine's lock go as the
// process ends, so no new Engine opens a file this one still holds.
func endNow(clean bool, exit func(code int), kill func()) {
	flushed := make(chan struct{})
	go func() {
		defer close(flushed)
		flushLog()
	}()
	select {
	case <-flushed:
	case <-time.After(flushLimit):
	}
	if clean {
		exited := make(chan struct{})
		go func() {
			defer close(exited)
			exit(0)
		}()
		select {
		case <-exited:
		case <-time.After(exitLimit):
		}
	}
	kill()
	exit(1)
}

// killed kills this process, and returns only where the kill did not take.
func killed() {
	if p, err := os.FindProcess(os.Getpid()); err == nil && p.Kill() == nil {
		time.Sleep(time.Minute) // the kill is on its way
	}
}
