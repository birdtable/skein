package index

import (
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"testing"

	"github.com/birdtable/go-files/appdirs"
)

// #3441, D8 rule 15, and the hub's ruling of 3 Dec: a volume go-files calls
// local opens the index as "local"; a file system it can't place opens as
// "unknown", never "local", as Linux allowed an unlisted one before; a
// network share, FUSE, a sync provider's folder, and a system whose volumes
// go-files can't read are refused, naming what was read. Another error is
// passed on as it is. go-files' own rules for each system are tested there.
//
// What it costs when this fails: an index on a share or a FUSE mount, where
// WAL's map and flock don't hold; a Linux host on a file system go-files
// does not list refused where it ran yesterday; or an unplaced disk called
// local.
func TestOnlyANetworkOrFuseVolumeIsRefusedAndAnUnknownOneOpensAsUnknown(t *testing.T) {
	t.Parallel()
	unsupported := &fs.PathError{Op: "volume", Path: "/x", Err: fmt.Errorf("no: %w", errors.ErrUnsupported)}
	for _, c := range []struct {
		v     appdirs.VolumeInfo
		err   error
		disk  string // "" for refused
		names string
	}{
		{appdirs.VolumeInfo{Type: "apfs", Kind: appdirs.Local}, nil, "local", ""},
		{appdirs.VolumeInfo{Type: "ext4", Kind: appdirs.Local}, nil, "local", ""},
		{appdirs.VolumeInfo{Type: "ecryptfs", Kind: appdirs.Unknown}, nil, "unknown", ""},
		{appdirs.VolumeInfo{}, nil, "unknown", ""},
		{appdirs.VolumeInfo{Type: "nfs4", Kind: appdirs.Network}, nil, "", "nfs4, which go-files reads as network"},
		{appdirs.VolumeInfo{Type: "smbfs", Kind: appdirs.Network}, nil, "", "smbfs, which go-files reads as network"},
		{appdirs.VolumeInfo{Type: "fuse.sshfs", Kind: appdirs.FUSE}, nil, "", "fuse.sshfs, which go-files reads as fuse"},
		{appdirs.VolumeInfo{Type: "apfs", Kind: appdirs.SyncPlaceholder}, nil, "", "apfs, which go-files reads as sync placeholder"},
		{appdirs.VolumeInfo{}, unsupported, "", "this system's volumes can't be read"},
	} {
		volume := func(string) (appdirs.VolumeInfo, error) { return c.v, c.err }
		disk, err := local("/x", volume)
		switch {
		case c.disk != "" && (err != nil || disk != c.disk):
			t.Errorf("%+v %v: %q, %v; want %q", c.v, c.err, disk, err, c.disk)
		case c.disk == "" && !errors.Is(err, ErrNotLocal):
			t.Errorf("%+v %v: not refused as not local: %q, %v", c.v, c.err, disk, err)
		case c.disk == "" && !strings.Contains(err.Error(), c.names):
			t.Errorf("%+v %v: %v does not name %q", c.v, c.err, err, c.names)
		}
	}
	missing := &fs.PathError{Op: "volume", Path: "/x", Err: fs.ErrNotExist}
	volume := func(string) (appdirs.VolumeInfo, error) { return appdirs.VolumeInfo{}, missing }
	if _, err := local("/x", volume); !errors.Is(err, fs.ErrNotExist) || errors.Is(err, ErrNotLocal) {
		t.Errorf("a folder that is not there: %v, want the read's own error", err)
	}
}
