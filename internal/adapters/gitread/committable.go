package gitread

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Committable is what a commit of a few named files on dir's branch depends on.
type Committable struct {
	// Branch is the branch dir has out, "" on none, and Main the repo's main
	// one: origin's default, or main or master where the repo names none.
	Branch, Main string
	// Head is the commit Branch is at, "" where it has none yet.
	Head string
	// Underway is what git is in the middle of here, as "a merge", or "".
	Underway string
	// Staged is how many paths are staged for the next commit, those a merge left
	// in conflict with them.
	Staged int
}

// ReadCommittable reads dir's Committable. A part that could not be read is the
// error, and never an answer that lets a commit through.
func ReadCommittable(ctx context.Context, dir string) (Committable, error) {
	var c Committable
	own, err := GitDir(ctx, dir)
	if err != nil {
		return Committable{}, err
	}
	if c.Branch, _ = strings.CutPrefix(symref(filepath.Join(own, headFile)), "refs/heads/"); c.Branch != "" {
		if c.Head, err = RefAt(ctx, dir, "refs/heads/"+c.Branch); err != nil {
			return Committable{}, err
		}
	}
	if c.Main, err = mainBranch(ctx, dir, c.Branch); err != nil {
		return Committable{}, err
	}
	if c.Underway, err = underway(own); err != nil {
		return Committable{}, err
	}
	g, err := statusGit(StatusTimeout())
	if err != nil {
		return Committable{}, err
	}
	top, err := Toplevel(ctx, dir)
	if err != nil {
		return Committable{}, err
	}
	st, err := g.Status(ctx, top)
	if err != nil {
		return Committable{}, statusErr(err)
	}
	c.Staged = st.Staged + st.Unmerged
	return c, nil
}

// mainBranch is the repo's main branch: origin's default, or with none named,
// main, or master where there is no main.
func mainBranch(ctx context.Context, dir, on string) (string, error) {
	switch name, _, err := Default(ctx, dir); {
	case err != nil:
		return "", err
	case name != "":
		return strings.TrimPrefix(name, "origin/"), nil
	}
	if on == "main" {
		return on, nil
	}
	at, err := RefAt(ctx, dir, "refs/heads/main")
	if err != nil {
		return "", err
	}
	master, err := RefAt(ctx, dir, "refs/heads/master")
	if err != nil {
		return "", err
	}
	if at == "" && (master != "" || on == "master") {
		return "master", nil
	}
	return "main", nil
}

// underway is what the repo whose git files are in own is in the middle of,
// from the files git keeps while it is.
func underway(own string) (string, error) {
	for _, w := range []struct {
		what  string
		files []string
	}{
		{"a rebase", []string{"rebase-merge", "rebase-apply"}},
		{"a merge", []string{"MERGE_HEAD"}},
		{"a cherry-pick", []string{"CHERRY_PICK_HEAD"}},
		{"a revert", []string{"REVERT_HEAD"}},
	} {
		for _, f := range w.files {
			_, err := os.Lstat(filepath.Join(own, f))
			if err == nil {
				return w.what, nil
			}
			if !errors.Is(err, os.ErrNotExist) {
				return "", err
			}
		}
	}
	return "", nil
}

// Untouched is whether git tracks nothing at any of paths, each from dir with
// /. A file a person deleted and has not committed is
// tracked still, so it is theirs.
func Untouched(ctx context.Context, dir string, paths []string) (bool, error) {
	out, err := read(ctx, ShortTimeout(), dir, "ls-files", "-z")
	if err != nil {
		return false, err
	}
	tracked := nul(out)
	return !slices.ContainsFunc(paths, func(p string) bool { return slices.Contains(tracked, p) }), nil
}
