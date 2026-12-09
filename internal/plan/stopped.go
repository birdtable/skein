package plan

// A stop's hold: stop NAME, stop --team and stop --all write the
// agents they stand down into the project's stopped.json, and the plan
// leaves each one down, so a running up --apply --watch does not start
// again what a person just stopped. The next up --apply, without --watch,
// releases them all, and start NAME --apply releases one. The watch never
// releases: launchd restarts it on its own, and a restart is not a
// person asking for the fleet back.
//
// An idle stand-down holds its agent asleep in the same file: the
// watch put it down, so up --apply leaves it down, and start NAME wakes it
// (a note, once notes wake an agent). A person's stop is never woken.
//
// A park holds its agent parked: closed at its prompt with no
// stand-down, so up --apply leaves it down, and start NAME or a note
// resumes its conversation.
//
// A person's stop outranks both: a park or an idle stand-down of an
// agent a stop holds keeps the stop's hold, and only a note an agent or a
// person sent wakes one asleep or parked, never a notice skein filed itself.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"time"

	"github.com/birdtable/go-files/lock"
	"github.com/birdtable/go-files/write"
)

// holdsWithin bounds the wait for the holds file's own lock: its holders
// each read and write one small file, so a wait this long is a fault.
var holdsWithin = 10 * time.Second //nolint:gochecknoglobals // a test shortens it

// locked runs change holding the lock of the holds at path, beside it: two
// stops at once each read the holds the other wrote, and neither writes
// over the other's agent.
func locked(path string, change func() error) error {
	if err := folderOf(path); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), holdsWithin) //nolint:forbidigo // go.concurrency.1: bounded by holdsWithin; the holds' writers take no context
	defer cancel()
	l, err := lock.Wait(ctx, path+".lock", "")
	if err != nil {
		return fmt.Errorf("%s's lock: %w", filepath.Base(path), err)
	}
	defer l.Release() //nolint:errcheck // the lock goes with the process anyway
	return change()
}

// A Stop is who stood an agent down, and when.
type Stop struct {
	// By is who held it: the command a person or an agent ran ("stop",
	// "stop --team core", "stop --all"), the one who ran skein park, or
	// BySkein for a hold skein made on its own.
	By string    `json:"by"`
	At time.Time `json:"at"`
	// Reason is Asleep for an idle stand-down, Parked for a park, "" for a
	// person's stop.
	Reason string `json:"reason,omitempty"`
	// For is why skein held it: IdleTimeout for an idle stand-down, or why
	// a park made room and whom for; "" for a park asked by name.
	For string `json:"for,omitempty"`
}

// BySkein is the By of a hold skein made on its own, which no person asked
// for: an idle stand-down, and a park a round made for room or for notes.
const BySkein = "skein"

// IdleTimeout is the For of an idle stand-down's hold: idle past its
// idle_timeout.
const IdleTimeout = "idle_timeout"

// Asleep is the hold of an agent stood down idle: past its idle_timeout, or
// the longest idle while a start waits on memory.
const Asleep = "asleep"

// Parked is the hold of an agent a park closed at its prompt.
const Parked = "parked"

// Wakes is whether a hold of reason is lifted by a note or a start, and
// left by up --apply: asleep or parked, never a person's stop.
func Wakes(reason string) bool { return reason == Asleep || reason == Parked }

type stoppedFile struct {
	Agents map[string]Stop `json:"agents"`
}

// ReadStopped is the holds at path, none when there is no file.
func ReadStopped(path string) (map[string]Stop, error) {
	b, err := os.ReadFile(path) //nolint:gosec // skein's own state
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]Stop{}, nil
	}
	if err != nil {
		return nil, err
	}
	var f stoppedFile
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	if f.Agents == nil {
		f.Agents = map[string]Stop{}
	}
	return f.Agents, nil
}

// PutDown is when each parked or asleep agent was put down, from the times of
// the holds at path: none when they cannot be read, which leaves a lead's idle
// dated by its own.
func PutDown(path string) map[string]time.Time {
	out := map[string]time.Time{}
	holds, err := ReadStopped(path)
	if err != nil {
		return out
	}
	for name, h := range holds {
		out[name] = h.At
	}
	return out
}

// HoldStopped adds agents to the holds at path, each by by at now.
func HoldStopped(path string, agents []string, by string, now time.Time) error {
	return locked(path, func() error {
		holds, err := ReadStopped(path)
		if err != nil {
			return err
		}
		for _, a := range agents {
			holds[a] = Stop{By: by, At: now.UTC()}
		}
		return writeStopped(path, holds)
	})
}

// HoldAsleep holds agent asleep at path: stood down by skein at now, idle
// past its idle_timeout, whoever ran the round.
func HoldAsleep(path, agent string, now time.Time) error {
	return hold(path, agent, Stop{By: BySkein, At: now.UTC(), Reason: Asleep, For: IdleTimeout})
}

// HoldParked holds agent parked at path: closed at its prompt, by by at now,
// for whom it made room ("" for none).
func HoldParked(path, agent, by, forWhom string, now time.Time) error {
	return hold(path, agent, Stop{By: by, At: now.UTC(), Reason: Parked, For: forWhom})
}

// hold writes s for agent, unless a person's stop holds it already: a park or
// an idle stand-down of an agent a person stopped closes it and leaves the
// stop's hold as it was, so no note wakes it.
func hold(path, agent string, s Stop) error {
	return locked(path, func() error {
		holds, err := ReadStopped(path)
		if err != nil {
			return err
		}
		if h, ok := holds[agent]; ok && !Wakes(h.Reason) {
			return nil
		}
		holds[agent] = s
		return writeStopped(path, holds)
	})
}

// Liftable is who of the holds at path ReleaseStopped would release for
// agents, sorted.
func Liftable(path string, agents []string) ([]string, error) {
	holds, err := ReadStopped(path)
	if err != nil {
		return nil, err
	}
	return liftable(holds, agents), nil
}

func liftable(holds map[string]Stop, agents []string) []string {
	var out []string
	for a, h := range holds {
		if (agents == nil && !Wakes(h.Reason)) || slices.Contains(agents, a) {
			out = append(out, a)
		}
	}
	sort.Strings(out)
	return out
}

// ReleaseStopped takes agents out of the holds at path, and returns those it
// released, sorted. agents nil is every person's stop, and no agent asleep
// or parked: up --apply asks for the fleet back, and an idle agent stays
// down until something wakes it.
func ReleaseStopped(path string, agents []string) (out []string, err error) {
	err = locked(path, func() error {
		out, err = release(path, agents)
		return err
	})
	return out, err
}

// release is ReleaseStopped's work, under the holds' lock.
func release(path string, agents []string) ([]string, error) {
	holds, err := ReadStopped(path)
	if err != nil || len(holds) == 0 {
		return nil, err
	}
	out := liftable(holds, agents)
	if len(out) == 0 {
		return nil, nil
	}
	for _, a := range out {
		delete(holds, a)
	}
	if len(holds) == 0 {
		err = os.Remove(path)
	} else {
		err = writeStopped(path, holds)
	}
	return out, err
}

// LetGo takes agent's own asleep or parked hold out of path: a park or an
// idle stand-down undone, or a note that woke it. A person's stop is left,
// since only start and up --apply release one.
func LetGo(path, agent string) error {
	return locked(path, func() error {
		holds, err := ReadStopped(path)
		if err != nil {
			return err
		}
		if h, ok := holds[agent]; !ok || !Wakes(h.Reason) {
			return nil
		}
		_, err = release(path, []string{agent})
		return err
	})
}

// folderOf makes the folder the holds at path live in.
func folderOf(path string) error { return os.MkdirAll(filepath.Dir(path), 0o700) }

func writeStopped(path string, holds map[string]Stop) error {
	if err := folderOf(path); err != nil {
		return err
	}
	b, err := json.MarshalIndent(stoppedFile{Agents: holds}, "", "  ")
	if err != nil {
		return err
	}
	return write.File(path, append(b, '\n'), write.Mode(0o600))
}
