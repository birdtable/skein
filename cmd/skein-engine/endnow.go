package main

import (
	"os"
	"time"
)

// flushLog writes out what the day log still holds; main sets it.
var flushLog = func() {} //nolint:gochecknoglobals // the day log is the process's, taken in main

// flushLimit is how long endNow gives the day log: its stop waits for the end
// of a pipe, which a child that inherited it can hold open for good.
const flushLimit = time.Second

// endNow ends this process where a database's close has not returned, and
// does not return. It kills the process (TerminateProcess on Windows), since
// an exit runs C's exit code, which can wait on DuckDB's threads. The kernel
// lets the Engine's lock go as the process ends, so no new Engine opens a
// file this one still holds.
func endNow() {
	flushed := make(chan struct{})
	go func() {
		defer close(flushed)
		flushLog()
	}()
	select {
	case <-flushed:
	case <-time.After(flushLimit):
	}
	if p, err := os.FindProcess(os.Getpid()); err == nil && p.Kill() == nil {
		time.Sleep(time.Minute) // the kill is on its way
	}
	os.Exit(1) //nolint:revive // deep-exit: the end where the kill did not take, from where no return can reach main
}
