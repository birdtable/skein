package cmd

import (
	"fmt"
	"io"
	"os"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Confine is skein job's step in the job's own process: it sets the block of
// signals on itself and becomes program with args. It returns only where
// program did not run, with why on stderr and, where that is the block, in
// the file report, which skein job reads and ends refused on.
func Confine(report, program string, args []string) int {
	_, errOut := Console().Passthrough()
	return enterBlock(spec.Wired.SignalBlock(), errOut, report, program, args)
}

// enterBlock is Confine by b. Every return ends the process: a block that failed
// may be half set on it, so nothing else is run in it.
func enterBlock(b spec.SignalBlock, errOut io.Writer, report, program string, args []string) int {
	if b == nil {
		_, _ = fmt.Fprintln(errOut, "skein: this build has no block of signals, so nothing was run") //nolint:errcheck // a stderr that fails has no one to tell
		return ending.Code(ending.Refused)
	}
	err := b.Enter(report, program, args, os.Environ()) //nolint:forbidigo // a job's command gets its caller's environment, whole
	_, _ = fmt.Fprintf(errOut, "skein: %v\n", err)      //nolint:errcheck // a stderr that fails has no one to tell
	return ending.Code(ending.Failed)
}
