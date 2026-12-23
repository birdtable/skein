package machine

// What kind of volume holds a folder, through go-files' appdirs.Volume, never a
// program (R8): doctor's question of the folders skein locks files in.

import (
	"github.com/birdtable/go-files/appdirs"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Volume is what holds dir, read at dir or, where it is not made yet, at its
// nearest parent that is, as Disk reads it.
func Volume(dir string) spec.VolumeReading {
	at, err := existing(dir)
	if err != nil {
		return spec.VolumeReading{Local: spec.Unread, Why: err.Error()}
	}
	return volumeRead(appdirs.Volume(at))
}

// volumeRead is go-files' answer as skein reads it. A kind it could not place is
// unread and never No: WSL 1's own disk is one, as its Windows drives are.
func volumeRead(v appdirs.VolumeInfo, err error) spec.VolumeReading {
	switch {
	case err != nil:
		return spec.VolumeReading{Local: spec.Unread, Why: err.Error()}
	case v.Kind == appdirs.Unknown:
		return spec.VolumeReading{Local: spec.Unread, Type: v.Type, Why: "its file system, " + v.Type + ", is none skein can place"}
	case v.Local():
		return spec.VolumeReading{Local: spec.Yes, Type: v.Type}
	}
	return spec.VolumeReading{Local: spec.No, Type: v.Type}
}
