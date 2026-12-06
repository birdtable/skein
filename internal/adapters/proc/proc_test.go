package proc

import (
	"errors"
	"os"
	"testing"
)

// This test's own process is running, and has a start time.
func TestThisProcessHasAStartTime(t *testing.T) {
	got, err := Start(os.Getpid())
	if err != nil || got == "" {
		t.Errorf("%q, %v", got, err)
	}
	if _, err := Start(0); !errors.Is(err, ErrGone) {
		t.Errorf("pid 0: %v", err)
	}
}
