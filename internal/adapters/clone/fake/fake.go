// Package fake is a spec.Cloner for tests: a plain copy of the folder,
// files, folders and links, with each call recorded, or spec.ErrNoClone
// when No is set.
package fake

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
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
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		to := filepath.Join(dst, rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case d.IsDir():
			return os.MkdirAll(to, info.Mode().Perm())
		case d.Type()&fs.ModeSymlink != 0:
			link, err := os.Readlink(p)
			if err != nil {
				return err
			}
			return os.Symlink(link, to)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(to, b, info.Mode().Perm())
	})
	if err != nil {
		return errors.Join(err, os.RemoveAll(dst))
	}
	return nil
}
