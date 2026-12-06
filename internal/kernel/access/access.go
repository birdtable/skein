// Package access is one reading about an access skein needs, as it crosses
// the layers: an adapter reads it, domain/words
// turns it into a finding, and doctor and the plan print that one finding.
// kernel/spec is at the kernel's size, so the slot has its own package. It
// imports nothing of skein's but spec.
package access

import (
	"errors"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// ErrDenied is what a fetch's error is when git refused the login, not the
// network: the A-1 finding for a repo already cloned, read from the fetch the
// plan makes anyway.
var ErrDenied = errors.New("the remote refused the machine's login")

// A Refusal is an ErrDenied error that can say its reading for repo.
type Refusal interface{ Reading(repo string) Access }

// The checks, by the word a finding leads with.
const (
	Git = "git" // A-1: the machine's git login reaches a roster repo
)

// An Access is what was asked and what came back. Adapters never word a
// finding: they say what they read, in the tool's own words.
type Access struct {
	Check string // one of the checks above
	Of    string // the repo, the home, the launcher, the host
	// Got is Yes usable, No missing, and Unread when it could not be read,
	// which blocks a start as No does (R5, R9).
	Got spec.Tri
	// Detail is the tool's own words, redacted, for the finding.
	Detail string
	// Where is where the access is set, as the adapter knows it.
	Where string
}
