package spec

// What skein keeps of the messages its agents send and of the runs they wait
// on, each behind a port: contract.SendLog and contract.WaitRecord hold an
// implementation to it.

import (
	"context"
	"fmt"
	"time"
)

// A SendCount is one message Agent of Project is about to send To, counted
// against Limit over the Window ending At.
type SendCount struct {
	Project, Agent, To string
	At                 time.Time
	Window             time.Duration
	Limit              int
}

// SendLog counts the messages an agent sends each receiver.
type SendLog interface { //nolint:iface // a port: implemented and called outside this package
	// CountSend says how many sends from c's agent to c's receiver lie in
	// the window before this one, and records this one only when that is
	// under the limit, in one step: two counted at once count each other.
	CountSend(ctx context.Context, c SendCount) (int, error)
}

// A Wait is an agent's ask to be told once when a CI run of Repo ends: run
// Run, or the first run on branch or tag Ref made at or after Since. It is
// given up at Until, told as unseen.
type Wait struct {
	Agent string `json:"agent"`
	Repo  string `json:"repo"`
	// Run is the forge's id of the run waited on, "" for a wait on Ref.
	Run string `json:"run,omitempty"`
	Ref string `json:"ref,omitempty"`
	// Since is when the wait was asked.
	Since time.Time `json:"since"`
	Until time.Time `json:"until"`
	// Created is when the forge made the run a Run wait names, which may be
	// long before Since: a read of the runs made since Since misses it.
	Created time.Time `json:"created,omitzero"`
}

// Same is whether w and o ask for the same thing.
func (w Wait) Same(o Wait) bool {
	return w.Agent == o.Agent && w.Repo == o.Repo && w.Run == o.Run && w.Ref == o.Ref
}

// From is the time a read of the runs must reach back to for w to find its
// run: the run's own creation time for a wait on a run, else Since.
func (w Wait) From() time.Time {
	if w.Run != "" && !w.Created.IsZero() {
		return w.Created
	}
	return w.Since
}

// Check is what w lacks to be recorded, nil when nothing.
func (w Wait) Check() error {
	if w.Agent == "" || w.Repo == "" || (w.Run == "") == (w.Ref == "") || w.Since.IsZero() || !w.Until.After(w.Since) {
		return fmt.Errorf("a wait names an agent, a repo, a run or a ref and a span of time: %+v", w)
	}
	return nil
}

// WaitRecord holds each project's waits.
type WaitRecord interface { //nolint:iface // a port: implemented and called outside this package
	// PutWait records w, replacing the wait that asks for the same thing.
	// A wait that fails Check is refused.
	PutWait(ctx context.Context, project string, w Wait) error
	// RemoveWait drops the wait that asks for what w does, none when there
	// is none.
	RemoveWait(ctx context.Context, project string, w Wait) error
	// Waits are project's waits, oldest first. A record that cannot be
	// read is an error, never a record with no waits (R5).
	Waits(ctx context.Context, project string) ([]Wait, error)
}
