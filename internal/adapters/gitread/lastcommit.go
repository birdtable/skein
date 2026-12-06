package gitread

// The last commit to a set of paths (#1983): a configuration version names
// the commit its roster's files came from, so a reviewed-change check can
// ask the forge who approved it. Read at the repository's HEAD, which is
// what is on disk, and never the default branch's: a local commit a person
// never pushed names itself, not the remote's.

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/birdtable/go-gitrun/gitrun"
	"github.com/birdtable/skein/internal/kernel/spec"
)

var objectName = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)

// LastCommit is the last commit on dir's HEAD that changed any of paths,
// each a file or folder under dir: rev-list -1 HEAD over them, then git
// status over them alone, so a path changed, staged or new since HEAD is
// Clean No. A status that cannot be read leaves the commit read and Clean
// Unread (R5). A path that climbs out of dir is refused before git runs.
func LastCommit(ctx context.Context, dir string, paths []string) (spec.LastCommit, error) {
	if len(paths) == 0 {
		return spec.LastCommit{}, errors.New("git rev-list: no path to read the last commit of")
	}
	root := folder(dir)
	vals := make([]gitrun.Value, 0, len(paths))
	for _, p := range paths {
		abs := filepath.Join(root, p)
		if filepath.IsAbs(p) {
			abs = filepath.Clean(p)
		}
		if abs != root && !strings.HasPrefix(abs, root+string(filepath.Separator)) {
			return spec.LastCommit{}, fmt.Errorf("git rev-list: %q is not under %s", p, root)
		}
		v, err := gitrun.Path().Value(abs)
		if err != nil {
			return spec.LastCommit{}, fmt.Errorf("git rev-list: %w", err)
		}
		vals = append(vals, v)
	}
	v := verb("rev-list", append(words("rev-list", "-1", "HEAD", "--"), slots(len(vals))...)...)
	v.Objects = true
	out, err := git(ctx, ShortTimeout(), root, v, vals...)
	if err != nil {
		return spec.LastCommit{}, err
	}
	sha := strings.TrimSpace(string(out))
	switch {
	case sha == "":
		return spec.LastCommit{}, fmt.Errorf("git rev-list: no commit on HEAD changed %s", strings.Join(paths, ", "))
	case !objectName.MatchString(sha):
		return spec.LastCommit{}, fmt.Errorf("git rev-list printed %q, not an object name", sha)
	}
	c := spec.LastCommit{SHA: sha, Clean: spec.Unread}
	dirty, serr := within(ctx, min(StatusTimeout(), MaxStatusTimeout), "status", func(ctx context.Context, g *gitrun.Git) ([]string, error) {
		if _, err := g.Status(ctx, root); err != nil { // refuses a filter the repository's config defines before any status runs
			return nil, err
		}
		return dirtyPaths(ctx, g, root, "normal", vals...)
	})
	c.Clean = cleanOf(dirty, serr)
	return c, nil
}

// cleanOf is whether a status over the paths found none dirty: Unread
// when it could not be read (R5), never Yes.
func cleanOf(dirty []string, err error) spec.Tri {
	switch {
	case err != nil:
		return spec.Unread
	case len(dirty) > 0:
		return spec.No
	}
	return spec.Yes
}

// slots are n path slots, each one value of gitrun's Path.
func slots(n int) []gitrun.Arg {
	out := make([]gitrun.Arg, n)
	for i := range out {
		out[i] = gitrun.Slot(gitrun.Path())
	}
	return out
}

// LastCommit is spec.Git's LastCommit.
func (DefaultBranch) LastCommit(ctx context.Context, dir string, paths []string) (spec.LastCommit, error) {
	return LastCommit(ctx, dir, paths)
}
