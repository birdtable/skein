package cmd

import (
	"fmt"
	"os"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Confine is skein job's step in the job's own process: it sets the block of
// signals on itself and becomes program with args. It returns only where
// program did not run, 126 as a shell gives one it could not run, with why
// on stderr and, where that is the block, in the file report.
func Confine(report, program string, args []string) int {
	_, errOut := Console().Passthrough()
	b := spec.Wired.SignalBlock()
	if b == nil {
		_, _ = fmt.Fprintln(errOut, "skein: this build has no block of signals, so nothing was run") //nolint:errcheck // a stderr that fails has no one to tell
		return 126
	}
	err := b.Enter(report, program, args, os.Environ()) //nolint:forbidigo // a job's command gets its caller's environment, whole
	_, _ = fmt.Fprintf(errOut, "skein: %v\n", err)      //nolint:errcheck // a stderr that fails has no one to tell
	return 126
}
