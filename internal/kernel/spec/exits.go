package spec

// The notice of a process's end: the system's own, so nothing polls for it.
// internal/adapters/proc fills it.

// An ExitWatch tells of the processes it watches as each ends.
type ExitWatch interface { //nolint:iface // port: the proc adapter implements it and the worker's watch calls it, outside this package
	// Watch watches the process pid that started at start, as a binding
	// records both. runs is false where that process has already ended, or
	// its pid is another's now: nothing is watched and Exits says nothing of
	// it. One watched already is watched on. An empty start is refused: a
	// pid alone may be any process's.
	Watch(pid int, start string) (runs bool, err error)
	// Exits gives each watched process once, as it ends. It is closed when
	// the watch ends.
	Exits() <-chan ProcExit
	// Err is why the watch ended, its context's end or a failure of the
	// system's wait, and nil while it runs.
	Err() error
}

// A ProcExit is one watched process that ended, as Watch was given it.
type ProcExit struct {
	PID   int
	Start string
}
