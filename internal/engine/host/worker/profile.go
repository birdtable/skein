package worker

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime/pprof"
	"slices"
	"time"
)

// ProfileKept is how many allocation profiles a worker keeps in its folder.
const ProfileKept = 5

// WriteAllocs writes the worker's allocation profile (runtime/pprof's allocs,
// every byte allocated since the process began, by where) into folder as
// allocs-<time>.pprof, and removes the oldest past ProfileKept. Two profiles
// taken a round apart differ by that round's allocation: go tool pprof
// -sample_index=alloc_space -base <earlier> <later>. An error is
// returned for the caller to say; the round it follows has run.
func WriteAllocs(folder string, now time.Time) error {
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return err
	}
	path := filepath.Join(folder, fmt.Sprintf("allocs-%s.pprof", now.UTC().Format("20060102-150405.000")))
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) //nolint:gosec // G304: a folder the person running the worker named
	if err != nil {
		return err
	}
	if err := pprof.Lookup("allocs").WriteTo(f, 0); err != nil {
		_ = f.Close() //nolint:errcheck // the write's error is the one to say
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	old, err := filepath.Glob(filepath.Join(folder, "allocs-*.pprof"))
	if err != nil {
		return err
	}
	slices.Sort(old) // the time in the name sorts oldest first
	for len(old) > ProfileKept {
		if err := os.Remove(old[0]); err != nil {
			return err
		}
		old = old[1:]
	}
	return nil
}

// Profiled is rounds, and with a folder named an allocation profile written
// into it as each round ends (WriteAllocs), its error said to say. With no
// folder it is rounds itself: nothing is written and nothing costs.
func Profiled(rounds func(string) func(), folder string, now func() time.Time, say func(error)) func(string) func() {
	if folder == "" {
		return rounds
	}
	return func(why string) func() {
		done := rounds(why)
		return func() {
			done()
			if err := WriteAllocs(folder, now()); err != nil {
				say(err)
			}
		}
	}
}
