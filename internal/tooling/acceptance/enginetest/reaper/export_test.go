package reaper

import (
	"time"

	gp "github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/tooling/standin"
)

// EndNoted is endNoted, for a test that gives it an end that fails.
func EndNoted(n standin.Noted, program string, end func(time.Duration) (gp.TreeEnd, error), grace time.Duration) (gp.TreeEnd, error) {
	return endNoted(n, program, end, grace)
}
