package hooks

// The permission guard's reads: the roster and the
// phase, from the cache, a stale one too, since the entry has the plain
// record's budget and fetches nothing. guard.Permit decides; a refusal is
// recorded as a guard.decision line with the call it refused.

import (
	"errors"
	"strings"

	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/domain/guard"
	"github.com/birdtable/skein/internal/domain/phase"
	"github.com/birdtable/skein/internal/kernel/redact"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// GuardPermit is the permission guard's name on its guard.decision line.
const GuardPermit = "permit"

// KeyCall is the call a permission dialog asks for, on its attention line.
const KeyCall = "call"

// CallLen is how much of the call a permission's record and refusal keep.
const CallLen = 200

// The reads a hook may be built without: none is read, so the phase is
// unread and may be unattended.
var (
	errNoRoster = errors.New("no roster is wired to the hook")
	errNoPhase  = errors.New("no phase source is wired to the hook")
)

// Permit is the answer to a permission dialog the runtime is about to
// show: Deny refuses it with the reason the agent reads, "" lets the dialog
// show. A session skein did not start is left to its person (R2).
func Permit(in spec.Event, d Deps) spec.Reply {
	if !d.Env.Skein() {
		return spec.Reply{}
	}
	p := guard.PermitInput{Call: CallOf(in)}
	if d.Load == nil {
		p.Roster = errNoRoster
	} else if t, err := d.Load(d.Env.Project); err != nil {
		p.Roster = err
	} else {
		f := t.Tree.Formation
		r := phase.Reading{Configured: f.Phase != nil}
		switch {
		case !r.Configured:
		case d.Phase == nil:
			r.Err = errNoPhase
		default:
			if src, err := d.Phase(f); err != nil {
				r.Err = err
			} else {
				r = observe.Phase(d.ctx(), f, src, observe.PhaseOptions{TakeStale: true, Now: d.now, Dirs: d.Dirs})
			}
		}
		p.Configured, p.StateErr = r.Configured, r.Err
		p.Unattended, p.Name, p.Decision = r.Rules.Unattended, r.File.Phase, r.File.Decision
	}
	v := verdictOf(guard.Permit(p))
	v.phase = p.Name
	return v.answer(GuardPermit, in, d)
}

// CallOf is the call a permission asks for, redacted and on one line: the
// tool, and its target where it has one. A shell call is its tool alone: the
// dialog may be refused, and no record holds any of a refused command.
func CallOf(in spec.Event) string {
	call := in.Tool
	if in.Command == "" && in.Target != "" {
		call = strings.TrimSpace(in.Tool + ": " + in.Target)
	}
	return Clip(redact.Shapes().String(call), CallLen)
}
