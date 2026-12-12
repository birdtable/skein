package process

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A roster reached through a linked folder is the roster it links to: a
// fleet owned by one path is owned again, put on call and kept on the list
// by the other, held by the path it was first owned by, and still refused
// for a roster that is another file.
//
// What it costs when this fails: on macOS, whose /var is a link, a command
// keeps a fleet by its roster's real path, and the next hand-over by the
// path as typed is refused as another roster, so nothing is applied.
func TestARosterThroughALinkedFolderIsTheSameFleet(t *testing.T) {
	t.Parallel()
	realFile := roster(t, "skein.toml")
	link := filepath.Join(filepath.Dir(roster(t, "other.toml")), "linked")
	if err := os.Symlink(filepath.Dir(realFile), link); err != nil {
		t.Skipf("no symbolic link here: %v", err) //nolint:forbidigo // a system that can't make one has no linked folder to hold
	}
	viaLink := filepath.Join(link, "skein.toml")
	f := NewFleets(time.Now)
	if _, err := f.Own(spec.Fleet{Name: "acme", File: realFile}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Own(spec.Fleet{Name: "acme", File: viaLink, Env: map[string]string{"A": "1"}}); err != nil {
		t.Errorf("acme owned again through the linked folder: %v", err)
	}
	if err := f.OnCall("acme", viaLink, nil); err != nil {
		t.Errorf("acme put on call through the linked folder: %v", err)
	}
	if o := f.Owned(); len(o) != 1 || o[0].File != realFile {
		t.Errorf("owned %v, want acme held by %s", o, realFile)
	}
	if _, err := f.Own(spec.Fleet{Name: "acme", File: roster(t, "skein.toml")}); err == nil {
		t.Error("acme owned with another roster file, in another folder")
	}
}
