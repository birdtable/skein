//go:build cgo

package store

import (
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

// SlowWrite is how long one transaction may hold the writer before TellSlow's
// func is told: past it, every request behind it waited as long.
const SlowWrite = 250 * time.Millisecond

// TellSlow has tell told each transaction that held the writer longer than
// SlowWrite: what queued its writes, by the function that called the store,
// and how long it took. It is told on the writer's goroutine, so it must not
// wait. A later TellSlow replaces tell; nil stops it.
func (w *Writer) TellSlow(tell func(what string, took time.Duration)) {
	if tell == nil {
		w.slow.Store(nil)
		return
	}
	w.slow.Store(&tell)
}

// slowWrite tells TellSlow's func of batch's transaction, began at began, where it
// held the writer past SlowWrite.
func (w *Writer) slowWrite(batch []job, began time.Time) {
	took := time.Since(began)
	tell := w.slow.Load()
	if tell == nil || took <= SlowWrite {
		return
	}
	var whats []string
	for _, j := range batch {
		if !slices.Contains(whats, j.what) {
			whats = append(whats, j.what)
		}
	}
	what := strings.Join(whats, ", ")
	if len(batch) > 1 {
		what += " (" + strconv.Itoa(len(batch)) + " writes)"
	}
	(*tell)(what, took)
}

// caller is the function outside the writer's queueing that queued a
// write, as "store.(*Writer).PutConfig": what a slow write line names.
func caller() string {
	var pcs [8]uintptr
	n := runtime.Callers(3, pcs[:])
	frames := runtime.CallersFrames(pcs[:n])
	for {
		f, more := frames.Next()
		name, _, _ := strings.Cut(f.Function[strings.LastIndex(f.Function, "/")+1:], ".func")
		if !strings.HasPrefix(name, "store.(*Writer).queue") {
			return name
		}
		if !more {
			return name
		}
	}
}
