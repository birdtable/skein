// Package runcost reads what this process has spent so far: the CPU time the
// system counts it, where a reader of it is handed in, and what the Go
// runtime counts, its heap allocations, its collector's CPU and its calls
// into C. A reading costs one metrics read and the CPU reader's call, so a
// round reads it at its start and at its end, and the difference is what
// the round spent.
package runcost

import (
	"cmp"
	"errors"
	"maps"
	"runtime/metrics"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/birdtable/skein/internal/kernel/programs"
)

// The Go runtime's metrics a reading takes.
const (
	allocs  = "/gc/heap/allocs:bytes"
	gcTotal = "/cpu/classes/gc/total:cpu-seconds"
	gcIdle  = "/cpu/classes/gc/mark/idle:cpu-seconds"
	cgo     = "/cgo/go-to-c-calls:calls"
)

// ErrNoCPU is a reading made with no CPU reader: the CPU time is unread.
var ErrNoCPU = errors.New("this build reads no process's own CPU time")

// Spent is what the process has spent since it started, or, as Since
// gives it, between two readings. CPU is user and system time as the
// system counts it, and CPUErr why it was not read, when it was not: a
// CPU time not read is never 0. AllocBytes is what the heap was given.
// GCCPU is the collector's own CPU, as the Go runtime estimates it, without
// the work it did on CPUs that had nothing else to do, and only for the
// collections that ended by the reading. CgoCalls counts calls from Go
// into C. Children counts the processes this process started, as each
// adapter that starts one tells Started, and Starts the same by what each
// ran ("git fetch": 1), absent what none started.
type Spent struct {
	CPU        time.Duration
	CPUErr     error
	AllocBytes int64
	GCCPU      time.Duration
	CgoCalls   int64
	Children   int64
	Starts     map[string]int64
}

// children is how many processes this process has started, each counted by
// the adapter that started it (Started).
var children atomic.Int64 //nolint:gochecknoglobals // the process's own count, as the runtime's metrics are

// starts is children by what each ran, under startsMu: a few dozen names
// at most, a program and its first word each.
//
//nolint:gochecknoglobals // the process's own count, as children is
var (
	startsMu sync.Mutex
	starts   = map[string]int64{}
)

// Started counts one process started by this one, what it ran as Name
// says it: each adapter that starts a program (R8) calls it once a start,
// whether or not the program ran well, so a round's cost says how many it
// forked and which.
func Started(what string) {
	children.Add(1)
	startsMu.Lock()
	starts[what]++
	startsMu.Unlock()
}

// Children is how many processes this process has started so far: a
// reading as cheap as one atomic load, for a round's steps.
func Children() int64 { return children.Load() }

// Name is what a start ran, as Started counts it: the program's own name
// and its first word that is not a flag, "git fetch", "tmux list-sessions",
// "launchctl print".
func Name(program string, args ...string) string {
	name := programs.Plain(program)
	for _, a := range args {
		if a != "" && !strings.HasPrefix(a, "-") {
			return name + " " + a
		}
	}
	return name
}

// Read is what the process has spent so far, its CPU time read by cpu,
// which may be nil.
func Read(cpu func() (time.Duration, error)) Spent {
	s := []metrics.Sample{{Name: allocs}, {Name: gcTotal}, {Name: gcIdle}, {Name: cgo}}
	metrics.Read(s)
	out := Spent{
		AllocBytes: int64(uintOf(s[0])), //nolint:gosec // a process's allocations are far below 2^63
		GCCPU:      seconds(floatOf(s[1]) - floatOf(s[2])),
		CgoCalls:   int64(uintOf(s[3])), //nolint:gosec // a count of calls is far below 2^63
		Children:   children.Load(),
		CPUErr:     ErrNoCPU,
	}
	startsMu.Lock()
	if len(starts) > 0 {
		out.Starts = maps.Clone(starts)
	}
	startsMu.Unlock()
	if cpu != nil {
		out.CPU, out.CPUErr = cpu()
	}
	return out
}

// Since is what was spent from the reading was to s. A CPU time unread at
// either end is unread in it.
func (s Spent) Since(was Spent) Spent {
	out := Spent{AllocBytes: s.AllocBytes - was.AllocBytes, GCCPU: s.GCCPU - was.GCCPU, CgoCalls: s.CgoCalls - was.CgoCalls,
		Children: s.Children - was.Children, CPU: s.CPU - was.CPU, CPUErr: cmp.Or(was.CPUErr, s.CPUErr)}
	for what, n := range s.Starts {
		if d := n - was.Starts[what]; d > 0 {
			if out.Starts == nil {
				out.Starts = map[string]int64{}
			}
			out.Starts[what] = d
		}
	}
	if out.CPUErr != nil {
		out.CPU = 0
	}
	return out
}

// uintOf is a sample's count, 0 where the runtime does not hold the metric.
func uintOf(s metrics.Sample) uint64 {
	if s.Value.Kind() != metrics.KindUint64 {
		return 0
	}
	return s.Value.Uint64()
}

// floatOf is a sample's figure, 0 where the runtime does not hold the metric.
func floatOf(s metrics.Sample) float64 {
	if s.Value.Kind() != metrics.KindFloat64 {
		return 0
	}
	return s.Value.Float64()
}

// seconds is f seconds as a Duration.
func seconds(f float64) time.Duration { return time.Duration(f * float64(time.Second)) }
