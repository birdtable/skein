// Package words is how skein says what it found:
// one text for a missing access, derived once from its reading, which
// doctor prints for the machine and the plan prints on each start it
// blocks. A finding names what is missing, where it is set and whose it is
// to mend: skein never asks for a setup step. The Finding and its
// words are words/contract's, which is what other
// packages take; this package derives one from a reading.
package words

import (
	"strings"

	"github.com/birdtable/skein/internal/domain/words/contract"
	"github.com/birdtable/skein/internal/kernel/access"
	"github.com/birdtable/skein/internal/kernel/redact"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Of is a's finding, and false when a is usable. An unread reading is a
// finding too: it blocks a start as a missing one does, and says what
// could not be read.
func Of(a access.Access) (contract.Finding, bool) {
	detail := redact.Shapes().String(strings.TrimSpace(a.Detail))
	var missing string
	switch a.Got {
	case spec.Yes:
		return contract.Finding{}, false
	case spec.No:
		missing = contract.NoAccess
	default:
		missing = contract.NotRead
	}
	if detail != "" {
		missing += " (" + detail + ")"
	}
	return contract.Finding{Check: a.Check, Of: a.Of, Missing: missing, Where: redact.Shapes().String(a.Where), Fix: fix(a.Check)}, true
}

// fix is who mends a missing access of check: git's is the repo's login, and
// any other is a login, which is a person's too (R6).
func fix(check string) string {
	if check == access.Git {
		return "the machine's git login for the repo, which is a person's"
	}
	return "a person's login on this machine; skein signs nobody in (R6)"
}
