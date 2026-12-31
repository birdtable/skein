package isolate_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/go-files/appdirs"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The folders a test is given are the ones this system reads, and a second
// call gives others.
//
// What it costs when this fails: a test on one system writes in the folders of
// whoever runs it, or two cases share a state folder.
func TestFoldersAreTheOnesTheSystemReads(t *testing.T) { //nolint:paralleltest // serial: Folders sets the process's own
	var before appdirs.Folders
	for range 2 {
		own := isolate.Folders(t)
		got, err := appdirs.HereWith("acme", appdirs.XDG, os.Getenv)
		if err != nil && !errors.Is(err, appdirs.ErrRun) {
			t.Fatal(err)
		}
		for in, at := range map[string]string{own.Config: got.Config, own.State: got.State, own.Cache: got.Cache, own.Data: got.Data} {
			if rel, err := filepath.Rel(in, at); err != nil || !filepath.IsLocal(rel) {
				t.Errorf("the system reads %q, want it in %q", at, in)
			}
		}
		if own.State == before.State {
			t.Errorf("a second call gave %q again", own.State)
		}
		before = own
	}
}
