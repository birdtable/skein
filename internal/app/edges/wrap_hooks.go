package edges

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// WrapHooks returns a spec.HookReader that calls h through r, one edge
// event per read of a folder's hooks, and registers git in Linked, since
// git names the folder. It holds no state of its own and changes no
// argument and no result.
func WrapHooks(h spec.HookReader, r *Recorder) spec.HookReader {
	_ = Register(gitLink) // the same Link every time, so it cannot be refused
	return &hooksEdge{h: h, r: r}
}

type hooksEdge struct {
	h spec.HookReader
	r *Recorder
}

// HookFindings is spec.HookReader's HookFindings, recorded, its target the folder.
func (w *hooksEdge) HookFindings(ctx context.Context, dir, path string) (out []spec.HookFinding, err error) {
	err = w.r.Call("git", "hooks", dir, func() (Sent, error) {
		out, err = w.h.HookFindings(ctx, dir, path)
		return Sent{}, err
	})
	return out, err
}
