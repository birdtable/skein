package guard

import (
	"errors"
	"strings"
	"testing"
)

// A permission dialog in an unattended phase is refused with the call and
// what to do instead; an attended phase, or a roster with no phase, leaves
// it to its person; an unread roster or phase refuses, since it may be
// unattended. The hook's own test holds what it prints.
//
// What it costs when this fails: an agent waits at a dialog nobody is
// there to answer, or a person's own dialog is answered for them.
func TestThePermissionGuardRefusesOnlyWhereNobodyWatches(t *testing.T) {
	t.Parallel()
	unread := errors.New("git fetch: no remote")
	for _, c := range []struct {
		name string
		in   PermitInput
		deny string
	}{
		{"unattended", PermitInput{Call: "Bash: git add -A", Configured: true, Unattended: true, Name: "night", Decision: "acme-14"}, "skein: Bash: git add -A: " + PermitWords + " (phase night, acme-14)"},
		{"attended", PermitInput{Call: "Bash: git add -A", Configured: true, Name: "building"}, ""},
		{"no phase", PermitInput{Call: "Bash: git add -A"}, ""},
		{"unread phase", PermitInput{Call: "Bash: git add -A", Configured: true, StateErr: unread}, "an unread phase may be unattended: git fetch: no remote"},
		{"unread roster", PermitInput{Call: "Bash: git add -A", Roster: unread}, "the roster could not be read"},
	} {
		d := Permit(c.in)
		switch {
		case c.deny == "" && (d.Deny || d.Reason != ""):
			t.Errorf("%s: refused %q", c.name, d.Reason)
		case c.deny != "" && (!d.Deny || !d.Held || !strings.Contains(d.Reason, c.deny)):
			t.Errorf("%s: %+v, want a refusal holding %q", c.name, d, c.deny)
		}
	}
}
