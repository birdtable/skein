package guard

// The permission guard: a permission dialog the runtime is about to show,
// in a phase nobody watches, is refused with a reason the agent can act on,
// since no person is there to answer it and the session would wait until
// one came. An attended phase, or a roster that names no phase, leaves the
// dialog to its person. A phase that can't be read refuses, since it may be
// unattended, as the ask guard's does.

import "fmt"

// PermitWords open the refusal: what the agent does instead of waiting.
const PermitWords = "no one is here to approve this in an unattended run: take another route the roster allows, or tell your lead with skein agent send what you need and why"

// A PermitInput is what the permission guard decides on.
type PermitInput struct {
	// Call is the call that asks: its tool, and the target it names.
	Call string
	// Roster is why the roster could not be read, nil when it was.
	Roster error
	// Configured is a roster that names a phase.
	Configured bool
	// StateErr is why the phase could not be read, nil when it was.
	StateErr error
	// Unattended is a phase that runs with nobody watching, and Name and
	// Decision are the phase's own words.
	Unattended     bool
	Name, Decision string
}

// Permit is the permission guard's decision on in: a refusal in an
// unattended or unread phase, and nothing, so the dialog shows, in any
// other. The ask list lets no one through: a permission is not a question.
func Permit(in PermitInput) Decision {
	deny := func(why string) Decision {
		return Decision{Deny: true, Held: true, Reason: fmt.Sprintf("skein: %s: %s (%s)", in.Call, PermitWords, why)}
	}
	switch {
	case in.Roster != nil:
		return deny("the roster could not be read, and an unread phase may be unattended: " + in.Roster.Error())
	case !in.Configured:
		return Decision{}
	case in.StateErr != nil:
		return deny("the phase could not be read, and an unread phase may be unattended: " + in.StateErr.Error())
	case !in.Unattended:
		return Decision{}
	}
	return deny(fmt.Sprintf("phase %s, %s", in.Name, in.Decision))
}
