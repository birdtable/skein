package dirs

import (
	"errors"
	"io/fs"
	"os"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// SameFolder is spec.SameFolder by os.SameFile. Of two paths where one is not
// there, they are two; where neither is, only their spelling is left, which
// says nothing of the file system they were on, so they are unread.
func SameFolder(a, b string) spec.Tri {
	at, aerr := os.Stat(a)
	bt, berr := os.Stat(b)
	aGone, bGone := errors.Is(aerr, fs.ErrNotExist), errors.Is(berr, fs.ErrNotExist)
	switch {
	case aerr == nil && berr == nil && os.SameFile(at, bt):
		return spec.Yes
	case aerr == nil && berr == nil, aGone && berr == nil, bGone && aerr == nil:
		return spec.No
	}
	return spec.Unread
}
