package edges

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/workspace"
)

// GitWriteLink is how the edges' table lists git's one write, which its
// wiring in cmd/skein gives WrapGitWrite: a row of its own beside git's
// reads, since its calls write.
func GitWriteLink() Link {
	return Link{
		Adapter:   "git/write",
		Direction: localExecAndFiles,
		Protocol:  "process: git clone, git worktree add, git merge --ff-only, git worktree remove, git commit of a new fleet's own files; a copy of the ignored files .worktreeinclude names",
		R9:        "closed for a start: a clone or a worktree not made refuses it; a locked fast-forward waits for the next round; a worktree not removed is kept, named; a commit not made is said, and the files stay as they are",
	}
}

// WrapGitWrite returns a workspace.GitWrite that calls g through r, one
// edge event per call, its target the folder written, and l, git's
// write's row, registered in Linked; it is an error only
// where Register refuses l. It holds no state of its own and changes no
// argument and no result (7.7 rule 10).
func WrapGitWrite(g workspace.GitWrite, r *Recorder, l Link) (workspace.GitWrite, error) {
	if err := Register(l); err != nil {
		return nil, err
	}
	return &gitWriteEdge{g: g, r: r, adapter: l.Adapter}, nil
}

type gitWriteEdge struct {
	g       workspace.GitWrite
	r       *Recorder
	adapter string
}

// Unwrap is the git write it records, for a check of how it was built.
func (w *gitWriteEdge) Unwrap() workspace.GitWrite { return w.g }

// act is a write recorded, refused once ctx's step may act no more.
func (w *gitWriteEdge) act(ctx context.Context, op, target string, fn func(context.Context) (Sent, error)) error {
	return act(ctx, func(fn func() (Sent, error)) error { return w.r.CallContext(ctx, w.adapter, op, target, fn) }, fn)
}

// Clone is workspace.GitWrite's Clone, recorded.
func (w *gitWriteEdge) Clone(ctx context.Context, url, dir string) error {
	return w.act(ctx, "clone", dir, func(ctx context.Context) (Sent, error) {
		return Sent{}, w.g.Clone(ctx, url, dir)
	})
}

// WorktreeAdd is workspace.GitWrite's WorktreeAdd, recorded.
func (w *gitWriteEdge) WorktreeAdd(ctx context.Context, main, dir, branch string, base workspace.Ref, create bool) error {
	return w.act(ctx, "worktree add", dir, func(ctx context.Context) (Sent, error) {
		return Sent{}, w.g.WorktreeAdd(ctx, main, dir, branch, base, create)
	})
}

// Include is workspace.GitWrite's Include, recorded.
func (w *gitWriteEdge) Include(ctx context.Context, main, dir string, files []string) (copied []string, err error) {
	err = w.act(ctx, "include", dir, func(ctx context.Context) (Sent, error) {
		copied, err = w.g.Include(ctx, main, dir, files)
		return Sent{}, err
	})
	return copied, err
}

// FastForward is workspace.GitWrite's FastForward, recorded.
func (w *gitWriteEdge) FastForward(ctx context.Context, clone, branch, lock string) error {
	return w.act(ctx, "fast-forward", clone, func(ctx context.Context) (Sent, error) {
		return Sent{}, w.g.FastForward(ctx, clone, branch, lock)
	})
}

// UnflipBare is workspace.GitWrite's UnflipBare, recorded.
func (w *gitWriteEdge) UnflipBare(ctx context.Context, clone, lock string) error {
	return w.act(ctx, "unflip bare", clone, func(ctx context.Context) (Sent, error) {
		return Sent{}, w.g.UnflipBare(ctx, clone, lock)
	})
}

// WorktreeRemove is workspace.GitWrite's WorktreeRemove, recorded.
func (w *gitWriteEdge) WorktreeRemove(ctx context.Context, main, dir string) error {
	return w.act(ctx, "worktree remove", dir, func(ctx context.Context) (Sent, error) {
		return Sent{}, w.g.WorktreeRemove(ctx, main, dir)
	})
}

// Flipped is workspace.GitWrite's Flipped: a read, passed through.
func (w *gitWriteEdge) Flipped(ctx context.Context, clone string) bool {
	return w.g.Flipped(ctx, clone)
}

// Commit is workspace.GitWrite's Commit, recorded.
func (w *gitWriteEdge) Commit(ctx context.Context, c workspace.FileCommit) error {
	return w.act(ctx, "commit", c.Dir, func(ctx context.Context) (Sent, error) {
		return Sent{}, w.g.Commit(ctx, c)
	})
}
