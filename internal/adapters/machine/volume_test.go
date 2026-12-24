package machine

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/go-files/appdirs"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// Each of go-files' answers is one of three: a disk of this machine's, a file
// system that is none, and unread for an error and for a kind it can't place.
//
// What it costs when this fails: a person on WSL 1 is told to move a home that
// is where it belongs, or a folder nobody could read is called fine (R5).
func TestAVolumeNobodyCanPlaceIsUnread(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		in   appdirs.VolumeInfo
		err  error
		want spec.Tri
		why  string
	}{
		{appdirs.VolumeInfo{Type: "ext4", Kind: appdirs.Local}, nil, spec.Yes, ""},
		{appdirs.VolumeInfo{Type: "9p", Kind: appdirs.Network}, nil, spec.No, ""},
		{appdirs.VolumeInfo{Type: "fuse.sshfs", Kind: appdirs.FUSE}, nil, spec.No, ""},
		{appdirs.VolumeInfo{Type: "apfs", Kind: appdirs.SyncPlaceholder}, nil, spec.No, ""},
		{appdirs.VolumeInfo{Type: "wslfs"}, nil, spec.Unread, "wslfs"},
		{appdirs.VolumeInfo{}, errors.New("permission denied"), spec.Unread, "permission denied"},
	} {
		got := volumeRead(c.in, c.err)
		if got.Local != c.want || got.Type != c.in.Type || !strings.Contains(got.Why, c.why) || (c.why == "") != (got.Why == "") {
			t.Errorf("%+v, %v: read %+v, want local %v saying %q", c.in, c.err, got, c.want, c.why)
		}
	}
}

// A folder not made yet reads as the parent that is there.
//
// What it costs when this fails: a clone nobody has made yet is unread on every
// first look.
func TestAFolderNotMadeYetReadsAsItsParentsVolume(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	if there, not := Volume(dir), Volume(filepath.Join(dir, "acme", "clone")); there != not {
		t.Errorf("the folder reads %+v, and one not made in it %+v", there, not)
	}
	if got := Volume(""); got.Local != spec.Unread || got.Why == "" {
		t.Errorf("no folder named reads %+v, want unread, saying why", got)
	}
}
