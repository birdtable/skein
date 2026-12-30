package edges

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// gitLink is how the table of edges lists the git adapters.
var gitLink = Link{
	Adapter:   "git",
	Direction: localExecAndFiles,
	Protocol:  "process: git status, a bounded fetch, git show",
	R9:        "closed for a stop: unknown refuses (R3); open for the phase, with the cache's age shown",
}

// WrapGit returns a spec.Git that calls g through r, one edge event per
// call, and registers git in Linked. It holds no state of its own and
// changes no argument and no result.
func WrapGit(g spec.Git, r *Recorder) spec.Git {
	_ = Register(gitLink) // the same Link every time, so it cannot be refused
	return &gitEdge{g: g, r: r}
}

type gitEdge struct {
	g spec.Git
	r *Recorder
}

// FetchIfOld is spec.Git's FetchIfOld, recorded.
func (w *gitEdge) FetchIfOld(ctx context.Context, clone string, age time.Duration, now time.Time) (at time.Time, err error) {
	err = w.r.Call("git", "fetch", clone, func() (Sent, error) {
		at, err = w.g.FetchIfOld(ctx, clone, age, now)
		return Sent{}, err
	})
	return at, err
}

// Files is spec.Git's Files, recorded.
func (w *gitEdge) Files(ctx context.Context, clone, dir string) (out []string, err error) {
	err = w.r.Call("git", "files", clone, func() (Sent, error) {
		out, err = w.g.Files(ctx, clone, dir)
		return Sent{}, err
	})
	return out, err
}

// Show is spec.Git's Show, recorded.
func (w *gitEdge) Show(ctx context.Context, clone, file string) (out []byte, err error) {
	err = w.r.Call("git", "show", clone, func() (Sent, error) {
		out, err = w.g.Show(ctx, clone, file)
		n := int64(len(out))
		return Sent{In: &n}, err
	})
	return out, err
}

// Blobs is spec.Git's Blobs, recorded.
func (w *gitEdge) Blobs(ctx context.Context, clone, dir string) (out map[string]string, err error) {
	err = w.r.Call("git", "blobs", clone, func() (Sent, error) {
		out, err = w.g.Blobs(ctx, clone, dir)
		return Sent{}, err
	})
	return out, err
}

// Blame is spec.Git's Blame, recorded.
func (w *gitEdge) Blame(ctx context.Context, clone, file string) (out []spec.Blamed, err error) {
	err = w.r.Call("git", "blame", clone, func() (Sent, error) {
		out, err = w.g.Blame(ctx, clone, file)
		return Sent{}, err
	})
	return out, err
}

// Status is spec.Git's Status, recorded.
func (w *gitEdge) Status(ctx context.Context, dir string) (out spec.Worktree, err error) {
	err = w.r.Call("git", "status", dir, func() (Sent, error) {
		out, err = w.g.Status(ctx, dir)
		return Sent{}, err
	})
	return out, err
}

// HeldStatus is the git reader's, recorded as a status; a Git that
// remembers nothing is asked for its Status.
func (w *gitEdge) HeldStatus(ctx context.Context, dir string) (out spec.Worktree, err error) {
	h, ok := w.g.(interface {
		HeldStatus(context.Context, string) (spec.Worktree, error)
	})
	if !ok {
		return w.Status(ctx, dir)
	}
	err = w.r.Call("git", "status", dir, func() (Sent, error) {
		out, err = h.HeldStatus(ctx, dir)
		return Sent{}, err
	})
	return out, err
}

// NoRemote is spec.Git's NoRemote, recorded.
func (w *gitEdge) NoRemote(ctx context.Context, dir string) (out []string, err error) {
	err = w.r.Call("git", "noremote", dir, func() (Sent, error) {
		out, err = w.g.NoRemote(ctx, dir)
		return Sent{}, err
	})
	return out, err
}

// Root is spec.Git's Root, recorded.
func (w *gitEdge) Root(ctx context.Context, dir string) (out string, err error) {
	err = w.r.Call("git", "root", dir, func() (Sent, error) {
		out, err = w.g.Root(ctx, dir)
		return Sent{}, err
	})
	return out, err
}

// LastCommit is spec.Git's LastCommit, recorded.
func (w *gitEdge) LastCommit(ctx context.Context, dir string, paths []string) (out spec.LastCommit, err error) {
	err = w.r.Call("git", "lastcommit", dir, func() (Sent, error) {
		out, err = w.g.LastCommit(ctx, dir, paths)
		return Sent{}, err
	})
	return out, err
}

// WrapCleanTree returns a read of the clean worktree's tree that calls read
// through r, one edge event per read, its op "cleantree" and its target the
// worktree, and registers git in Linked. It holds no state of its own and
// changes no argument and no result.
func WrapCleanTree(read func(ctx context.Context, dir string) (tree, why string, err error), r *Recorder) func(ctx context.Context, dir string) (tree, why string, err error) {
	_ = Register(gitLink) //nolint:errcheck // the same Link every time, so it cannot be refused
	return func(ctx context.Context, dir string) (tree, why string, err error) {
		err = r.Call("git", "cleantree", dir, func() (Sent, error) {
			tree, why, err = read(ctx, dir)
			return Sent{}, err
		})
		return tree, why, err
	}
}
