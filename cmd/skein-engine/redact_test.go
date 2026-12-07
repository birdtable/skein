//go:build cgo

package main

import (
	"strings"
	"testing"

	kredact "github.com/birdtable/skein/internal/kernel/redact"
)

// A running Engine takes out of the lines it seals the shapes skein's own
// commands take out, domain/redact's More among them: an npm token, which
// the kernel's own shapes do not know, is gone from a reason.
//
// What it costs when this fails: a secret a command would have hidden is
// sealed into a fleet's ledger chain, whose lines are never deleted.
func TestTheEngineRedactsWhatSkeinsCommandsRedact(t *testing.T) {
	t.Parallel()
	_, _, stop := engineUp(t)
	defer stop()
	token := "npm_" + strings.Repeat("a1b2c3", 7)
	if got := kredact.Shapes().String("published with " + token); strings.Contains(got, token) {
		t.Errorf("a reason the Engine seals keeps an npm token: %q", got)
	}
}
