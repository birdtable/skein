package watch

// What is left of a CI run's notes. No round reads a CI run: the sweep of
// open pull requests and the reads of waited runs were queries of the GitHub
// budget every agent on the machine shares (B-722). A fleet's record may
// still hold a told run's marks, which Round keeps for CIWindow as before,
// and the record of waits (spec.WaitRecord) stays, read by no round.

import (
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/tickets"
)

// CIWindow is how long the marks of a CI run told are kept: a round that
// reads no forge, or cannot, never tells one again.
const CIWindow = 2 * time.Hour

// Kinds of a waited run's finding, which a fleet's record may still hold
// marks of: CIWaited, the run ended, and CIWaitUnseen, the wait ran out.
const (
	CIWaited     = "CI"
	CIWaitUnseen = "CI wait ended unseen"
)

// isCI is whether kind is one of a CI run's findings, which Round keeps
// marks of for CIWindow and which are told as news, not as a stretch of time.
func isCI(kind string) bool { return kind == CIWaited || kind == CIWaitUnseen }

// ciKept is whether key, a mark in the ledger, is a CI run's told within
// CIWindow of now, which Round keeps whether or not this round found it.
func ciKept(key string, now time.Time) bool {
	parts := strings.SplitN(key, "|", 4)
	if len(parts) < 4 || !isCI(parts[1]) {
		return false
	}
	at, err := time.Parse(time.RFC3339, parts[2])
	return err == nil && now.Sub(at) < CIWindow
}

// WiredForge is the forge the commands read through: the ticket reader
// cmd/skein wires, nil where none is wired, as in a test.
func WiredForge() spec.Forge {
	if f, ok := tickets.Reader().(spec.Forge); ok {
		return f
	}
	return nil
}
