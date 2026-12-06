package gitread

import (
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	gofiles "github.com/birdtable/go-files/write"
)

// Export writes the files under sub at ref, those keep takes by their path
// from sub, into a temp folder of their own, which done removes. sub is ""
// for the repo's root.
func Export(ctx context.Context, dir, ref, sub string, keep func(string) bool) (to string, done func(), err error) {
	top, err := Root(ctx, dir)
	if err != nil {
		return "", nil, err
	}
	all, err := Files(ctx, top, ref, sub)
	if err != nil {
		return "", nil, err
	}
	to, err = os.MkdirTemp("", "skein-tree-")
	if err != nil {
		return "", nil, err
	}
	done = func() { _ = os.RemoveAll(to) } //nolint:errcheck // a temp folder left is the system's to clear
	for _, p := range all {
		f := p
		if sub != "" {
			f = strings.TrimPrefix(p, sub+"/")
		}
		if !keep(f) {
			continue
		}
		if err := export(ctx, top, ref, path.Join(sub, f), filepath.Join(to, filepath.FromSlash(f))); err != nil {
			done()
			return "", nil, err
		}
	}
	return to, done, nil
}

// export writes the file at ref to to, which must stay inside its folder.
func export(ctx context.Context, top, ref, file, to string) error {
	if !filepath.IsLocal(filepath.FromSlash(file)) {
		return fmt.Errorf("%s at %s: not a path inside the repo", file, ref)
	}
	b, err := Show(ctx, top, ref, file)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return err
	}
	return gofiles.File(to, b, gofiles.NoSync())
}
