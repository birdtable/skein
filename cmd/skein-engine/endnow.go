package main

import (
	"os"
	"time"
)

// flushLog writes out what the day log still holds; main sets it.
var flushLog = func() {} //nolint:gochecknoglobals // the day log is the process's, taken in main

// endNow ends this process where a database's close has not returned, and
// does not return. It kills the process (TerminateProcess on Windows), since
// an exit runs C's exit code, which can wait on DuckDB's threads. The kernel
// lets the Engine's lock go as the process ends, so no new Engine opens a
// file this one still holds.
func endNow() {
	flushLog()
	if p, err := os.FindProcess(os.Getpid()); err == nil && p.Kill() == nil {
		time.Sleep(time.Minute) // the kill is on its way
	}
	os.Exit(1) //nolint:revive // deep-exit: the end where the kill did not take, from where no return can reach main
}
