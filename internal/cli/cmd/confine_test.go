package cmd

import (
	"errors"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// failedBlock is a block whose Enter gives err.
type failedBlock struct {
	spec.SignalBlock
	err error
}

func (b failedBlock) Enter(string, string, []string, []string) error { return b.err }

// The step ends with a failing exit code whatever its block gives back, nil
// among them, since Enter returns only where the program did not run.
//
// What it costs when this fails: a step goes on in a process with half a block
// set, or a job that never ran reads as passed.
func TestTheConfineStepEndsOnEveryAnswerOfItsBlock(t *testing.T) {
	t.Parallel()
	for _, err := range []error{errors.New("no block"), spec.ErrNoBlockHere, nil} {
		var said strings.Builder
		if code := enterBlock(failedBlock{err: err}, &said, "report", "/bin/x", nil); code == 0 || said.Len() == 0 {
			t.Errorf("Enter gave %v: exit %d, said %q", err, code, said.String())
		}
	}
}
