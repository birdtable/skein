package machine

// [engine] worker_memory and worker_gc: what a fleet's worker holds its Go
// memory to. Unset, the soft limit follows the worker's live heap, far
// enough above it that the collector paces by GOGC and the limit only
// stops a heap that runs away; a size holds it there; off sets none.
// worker_gc is the collector's GOGC percent, and worker_profile a folder
// each worker writes its allocation profile into as a round ends. A worker
// reads them as it starts, and GOMEMLIMIT, GOGC or SKEIN_WORKER_PROFILE in
// its environment wins over them.

import "fmt"

// WorkerMemoryOff is [engine] worker_memory's value that sets no soft
// limit: the collector paces by GOGC alone.
const WorkerMemoryOff = "off"

// MinWorkerMemory is the least soft limit worker_memory takes: below it a
// small fleet's live heap already sits near the limit, and the collector
// runs without end.
const MinWorkerMemory = 64 << 20

// MinWorkerGC is the least GOGC percent worker_gc takes: below it the
// collector runs after every few MB allocated.
const MinWorkerGC = 25

// WorkerMemoryLimit is [engine] worker_memory: the soft limit a worker
// holds, 0 where it follows the live heap (unset, or refused by check),
// and off where it holds none.
func (e Engine) WorkerMemoryLimit() (limit int64, off bool) {
	if e.WorkerMemory == WorkerMemoryOff {
		return 0, true
	}
	if n, err := ParseSize(e.WorkerMemory); e.WorkerMemory != "" && err == nil && n >= MinWorkerMemory {
		return n, false
	}
	return 0, false
}

// WorkerGCPercent is [engine] worker_gc, 0 where it is unset or refused by
// check, which keeps Go's own.
func (e Engine) WorkerGCPercent() int {
	if e.WorkerGC == nil || *e.WorkerGC < MinWorkerGC {
		return 0
	}
	return *e.WorkerGC
}

// WorkerProfileEnv is the environment variable of the Engine that sets the
// folder a worker writes its allocation profile into; it wins over
// [engine] worker_profile.
const WorkerProfileEnv = "SKEIN_WORKER_PROFILE"

// WorkerProfileDir is the folder a worker writes its allocation profile
// into, "" for none: env, the variable's value, where set, else [engine]
// worker_profile.
func (e Engine) WorkerProfileDir(env string) string {
	if env != "" {
		return env
	}
	return e.WorkerProfile
}

// checkWorker is what is wrong with worker_memory and worker_gc.
func (e Engine) checkWorker() []error {
	var errs []error
	if v := e.WorkerMemory; v != "" && v != WorkerMemoryOff {
		if n, err := ParseSize(v); err != nil || n < MinWorkerMemory {
			errs = append(errs, fmt.Errorf("engine.worker_memory %q is not a size of 64M or more, such as 1G, or off", v))
		}
	}
	if n := e.WorkerGC; n != nil && *n < MinWorkerGC {
		errs = append(errs, fmt.Errorf("engine.worker_gc is %d, and the collector's percent is %d or more, such as 100", *n, MinWorkerGC))
	}
	return errs
}
