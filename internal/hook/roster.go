package hook

// A roster that does not load never reaches the default branch of its repo,
// and while the live one does not load, a push that carries one that does is
// the one the gate lets through.

import (
	"context"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"strings"

	"github.com/birdtable/skein/internal/adapters/gitread"
	"github.com/birdtable/skein/internal/app/hooks"
	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/machine"
)

// errUncommitted is a line that commits a roster file and pushes in one go:
// what it would push is not yet a commit to load.
var errUncommitted = errors.New("the line commits and pushes with a roster file not yet committed: commit first, then push in a command of its own")

// rosterOf is a project and the path of its roster file.
type rosterOf struct{ project, file string }

// pushedRoster is whether dir is a clone of the repo that holds project's
// roster, and, when it is, why the roster at src there does not load.
// Anything that says the repo is not the roster's is not fleet; a read that
// gave no answer, past its limit or the hook's, is hooks.ErrRosterUnread,
// which the gate refuses (R9). Only a push
// that changes a roster file is judged: one that leaves the roster as its
// base holds it, a run log on a stale base among them, is not refused for a
// roster it did not write. A push whose changes can't be read is judged.
func pushedRoster(ctx context.Context, d paths.Dirs, r rosterOf, dir, src string, commits bool) (fleet bool, err error) {
	project, file := r.project, r.file
	sub, ok, err := rosterIn(ctx, file, dir)
	if err != nil {
		return true, err
	}
	if !ok {
		return false, nil
	}
	if commits {
		if err := committed(ctx, dir, sub); err != nil {
			return true, err
		}
	}
	if !changesRoster(ctx, dir, sub, src) {
		return true, nil
	}
	return true, loadsAt(ctx, d, project, dir, sub, src)
}

// changesRoster is whether src carries a roster file in sub past origin's
// default branch, read without a fetch. A list that can't be read says yes.
func changesRoster(ctx context.Context, dir, sub, src string) bool {
	changed, err := gitread.Changed(ctx, dir, src)
	if err != nil {
		return true
	}
	for _, p := range changed {
		if f, ok := under(sub, p); ok && treeFile(f) {
			return true
		}
	}
	return false
}

// rosterIn is the folder, from the repo's root, that holds project's roster,
// when dir is a clone of that repo. A git that answered, a folder that is no
// repo or has no origin among them, says it is not; a read that gave no
// answer, its time run out or its caller's ended, is hooks.ErrRosterUnread.
func rosterIn(ctx context.Context, file, dir string) (string, bool, error) {
	if file == "" {
		return "", false, nil
	}
	home := filepath.Dir(file)
	want, err1 := gitread.Remote(ctx, home)
	got, err2 := gitread.Remote(ctx, dir)
	root, err3 := gitread.Root(ctx, home)
	for _, err := range []error{err1, err2, err3} {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			return "", false, fmt.Errorf("%w: %w", hooks.ErrRosterUnread, err)
		}
	}
	if err1 != nil || err2 != nil || err3 != nil || want != got {
		return "", false, nil //nolint:nilerr // git answered: a folder with no repo or no origin is not the roster's
	}
	sub, err := filepath.Rel(resolvedPath(root), resolvedPath(home))
	if err != nil || !filepath.IsLocal(sub) {
		return "", false, nil //nolint:nilerr // a roster outside its repo's root is not one a push carries
	}
	return filepath.ToSlash(sub), true, nil
}

// loadsAt is why the roster in sub at src, in the clone at dir, does not
// load.
func loadsAt(ctx context.Context, d paths.Dirs, project, dir, sub, src string) error {
	tree, done, err := gitread.Export(ctx, dir, src, strings.TrimPrefix(sub, "."), treeFile)
	if err != nil {
		return err
	}
	defer done()
	mf, err := machine.ConfigPath(d)
	if err != nil {
		return err
	}
	t, err := rostertree.Load(rostertree.Paths{Roster: filepath.Join(tree, "skein.toml"), Machine: mf, Dirs: d})
	if err != nil {
		return err
	}
	if t.Formation.Project != project {
		return fmt.Errorf("its skein.toml holds fleet %s, not %s", t.Formation.Project, project)
	}
	_, err = hooks.Rules(t.Formation)
	return err
}

// treeFile is whether file, a path from skein.toml's folder, is one the
// config's tree is read from: a file beside it, or one under kinds/ or
// agents/.
func treeFile(file string) bool {
	d := path.Dir(file)
	return (d == "." || d == formation.KindsDir || d == formation.AgentsDir) && (strings.HasSuffix(file, ".toml") || strings.HasSuffix(file, ".md"))
}

// committed refuses a roster file in sub that dir holds uncommitted.
func committed(ctx context.Context, dir, sub string) error {
	st, err := gitread.Read(ctx, dir)
	if err != nil {
		return err
	}
	for _, p := range st.Paths {
		if f, ok := under(sub, p); ok && treeFile(f) {
			return errUncommitted
		}
	}
	return nil
}

// under is p, a path in the repo, from the folder sub.
func under(sub, p string) (string, bool) {
	if sub == "." {
		return p, true
	}
	return strings.CutPrefix(p, sub+"/")
}

// resolvedPath is p by its real path, or p as given.
func resolvedPath(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}
