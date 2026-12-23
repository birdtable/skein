package edit

import (
	"github.com/birdtable/go-files/write"

	"github.com/birdtable/skein/internal/facts/starterfile"
)

// Save writes b over the roster file at path, skein.toml or a kind's or an
// agent's, in one step: a reader finds the old file or the new one, never a
// part. The file keeps its mode, and one that is not there is made.
func Save(path string, b []byte) error { return write.File(path, b, write.KeepMode()) }

// Create writes a roster file that must not be there yet. One that is there
// keeps every byte, and the error is fs.ErrExist.
func Create(path string, b []byte) error { return starterfile.WriteNew(path, b) }
