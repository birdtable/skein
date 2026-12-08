// Package jobtake writes the fact of a job slot take (G-537): one line in
// the ledger for each hold, written once the slot is free.
package jobtake

import (
	"time"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// A Timer times one take, from the ask to the release.
type Timer struct {
	asked, taken                 time.Time
	d                            paths.Dirs
	project, agent, job, command string
}

// Ask starts the wait for a slot of job. command comes masked.
func Ask(d paths.Dirs, project, agent, job, command string) *Timer {
	return &Timer{asked: time.Now(), d: d, project: project, agent: agent, job: job, command: command}
}

// Taken marks the slot as held and says how long the wait was.
func (t *Timer) Taken() time.Duration {
	t.taken = time.Now()
	return t.taken.Sub(t.asked)
}

// Release frees the slot, then writes the take: the append is never under
// the slot, and one that fails is said and changes nothing else (R9).
func (t *Timer) Release(free func() error, tell func(string, ...any)) {
	_ = free() //nolint:errcheck // a slot is also freed when its holder exits
	take := ledger.Take{Job: t.job, Command: t.command, Start: t.taken, End: time.Now(), WaitedS: int64(t.taken.Sub(t.asked) / time.Second)}
	if err := ledger.Append(t.d, ledger.TakeLine(t.project, t.agent, take)); err != nil {
		tell("skein: this %s slot take was not recorded: %v\n", t.job, err)
	}
}
