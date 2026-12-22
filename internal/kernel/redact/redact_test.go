package redact

import (
	"errors"
	"fmt"
	"io/fs"
	"testing"
)

// A file error loses its path and keeps what went wrong, so a home's
// folder, which names its user, never leaves the machine; any other error
// is its text, and no error is "".
func TestAFileErrorLosesItsPath(t *testing.T) {
	err := &fs.PathError{Op: "open", Path: "/home/someone/.claude/.claude.json", Err: fs.ErrPermission}
	if got := Pathless(fmt.Errorf("reading the home: %w", err)); got != "open: permission denied" {
		t.Errorf("a wrapped file error: %q", got)
	}
	if got := Pathless(errors.New("no home")); got != "no home" {
		t.Errorf("another error: %q", got)
	}
	if got := Pathless(nil); got != "" {
		t.Errorf("no error: %q", got)
	}
}
