// Package fake is a spec.Cloner for tests: a plain copy of the folder,
// its files and folders (os.CopyFS), with each call recorded, or spec.ErrNoClone
// when No is set.
package fake

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"sync"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.Cloner = (*Cloner)(nil)

// A Cloner copies; Calls are its calls, src then dst.
type Cloner struct {
	No    bool
	mu    sync.Mutex
	Calls [][2]string
}

// Clone copies src to dst, which must not exist; on an error the half
// made dst is removed.
func (c *Cloner) Clone(ctx context.Context, src, dst string) error {
	c.mu.Lock()
	c.Calls = append(c.Calls, [2]string{src, dst})
	c.mu.Unlock()
	if c.No {
		return spec.ErrNoClone
	}
	if _, err := os.Lstat(dst); err == nil {
		return fs.ErrExist
	}
	err := ctx.Err()
	if err == nil {
		err = os.CopyFS(dst, os.DirFS(src))
	}
	if err != nil {
		return errors.Join(err, os.RemoveAll(dst))
	}
	return nil
}
