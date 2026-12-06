// Package recorded is the runtime of a hosted platform that takes no hooks,
// a vendor's cloud agent: skein can neither start it nor guard it, and its
// facts come in through skein record or a source
// (#2331). It exists so such runs have a runtime name and a declared set of
// capabilities, every one off but status, instead of a special case. It
// runs nothing: no program, no command line (R8).
package recorded

import (
	"context"
	"errors"
	"fmt"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Name is the value of skein.toml's runtime that picks it.
const Name = "recorded"

// The reasons a capability is off, each the words of the refusal that
// says so, so plan and doctor read in Declared what a call is told.
const (
	// startsNothing is why every capability a start or a resume would give
	// is off: the platform's runs start on its vendor's side.
	startsNothing = "skein starts nothing on a hosted platform: its runs start on the vendor's side, " +
		"and their facts come in through skein record or a source"
	// noHooks is why every guard is off: no hook of skein's runs there.
	noHooks = "a hosted platform takes no hooks, so no guard of skein's holds there"
	// noProcess is why process is off.
	noProcess = "its runs are on the vendor's machines, in no process table skein reads"
	// noAccount is why account is off, as it is for every runtime.
	noAccount = "the runtime reads no account: usage is read from the account switcher, outside the runtime"
	// noAttach is why attach is off.
	noAttach = "a person reaches its runs on the vendor's own page, not through skein"
)

// A Reader is the recorded events of a platform's runs, each session one
// reading: what came in through skein record or a source, handed in by
// whoever wires the runtime, since the stores are above this layer. A
// session whose events could not be read is a reading with its error.
type Reader func(ctx context.Context) ([]spec.SessionRead, error)

// Recorded is one hosted platform's runtime.
type Recorded struct {
	// Platform is the platform's name, as the roster gives it: what each
	// refusal names.
	Platform string
	// Read is its recorded events; nil where none are wired.
	Read Reader
}

var _ spec.Runtime = (*Recorded)(nil)

// Name is "recorded".
func (*Recorded) Name() string { return Name }

// Detect refuses: there is no program of the platform's on this machine
// whose version could be read.
func (r *Recorded) Detect(context.Context) (spec.Info, error) {
	return spec.Info{}, fmt.Errorf("%s: no program of it runs on this machine, so no version is read: %s", r.platform(), startsNothing)
}

// Caps holds status alone: the recorded events say how each run stands.
func (*Recorded) Caps() spec.CapabilitySet {
	return spec.CapabilitySet{spec.CapStatus: true}
}

// Declared is the declaration of every capability: status on, every other
// off with its reason.
func Declared() spec.Caps {
	off := func(why string) spec.CapEntry { return spec.CapEntry{State: spec.CapOff, Reason: why} }
	return spec.Caps{
		spec.CapStatus: {State: spec.CapOn, Rung: spec.RungStream,
			Reason: "the recorded events, which came in through skein record or a source"},
		spec.CapSessionID:         off(startsNothing),
		spec.CapResume:            off(startsNothing),
		spec.CapBrief:             off(startsNothing),
		spec.CapBriefAfterCompact: off(startsNothing),
		spec.CapContextControl:    off(startsNothing),
		spec.CapStrictMCP:         off(startsNothing),
		spec.CapGuardDynamic:      off(noHooks),
		spec.CapGuardClosed:       off(noHooks),
		spec.CapAskBlock:          off(noHooks),
		spec.CapWakeIdle:          off(noHooks),
		spec.CapStopBlock:         off(noHooks),
		spec.CapWaiting:           off(noHooks),
		spec.CapMessaging:         off(noHooks),
		spec.CapOutputRewrite:     off(noHooks),
		spec.CapAccount:           off(noAccount),
		spec.CapAttach:            off(noAttach),
		spec.CapProcess:           off(noProcess),
	}
}

// Held is nil for a capability the platform holds, and for one it does
// not, the refusal that says why: every guard is reported as not held.
func (r *Recorded) Held(c spec.Capability) error {
	e, ok := Declared()[c]
	switch {
	case !ok:
		return fmt.Errorf("%s: %s is no capability", r.platform(), c)
	case e.State == spec.CapOff:
		return fmt.Errorf("%s does not hold %s: %s", r.platform(), c, e.Reason)
	}
	return nil
}

// Start refuses, naming the platform and the path its runs take: it is
// never a command line.
func (r *Recorded) Start(spec.StartSpec) (spec.Command, error) {
	return spec.Command{}, fmt.Errorf("%s is not started by skein: %s", r.platform(), startsNothing)
}

// Resume refuses as Start does.
func (r *Recorded) Resume(spec.SessionRef, spec.StartSpec) (spec.Command, error) {
	return spec.Command{}, fmt.Errorf("%s is not resumed by skein: %s", r.platform(), startsNothing)
}

// StandDown refuses: no request reaches a run that takes no hooks, and
// nothing is typed.
func (r *Recorded) StandDown(context.Context, spec.SessionRef, string) error {
	return fmt.Errorf("no stand-down reaches %s: %s", r.platform(), noHooks)
}

// ErrNotWired is Sessions with no recorded events wired.
var ErrNotWired = errors.New("no recorded events are wired")

// Sessions are the recorded events, as Read hands them, a reading that
// could not be read kept with its error (R5). With no Read they are an
// error, never an empty list.
func (r *Recorded) Sessions(ctx context.Context) ([]spec.SessionRead, error) {
	if r.Read == nil {
		return nil, fmt.Errorf("%s: %w", r.platform(), ErrNotWired)
	}
	reads, err := r.Read(ctx)
	if err != nil {
		return nil, fmt.Errorf("%s's recorded events: %w", r.platform(), err)
	}
	return reads, nil
}

// platform is the platform's name for a message, its runtime's where the
// roster gave none.
func (r *Recorded) platform() string {
	if r.Platform == "" {
		return "the " + Name + " runtime"
	}
	return r.Platform
}
