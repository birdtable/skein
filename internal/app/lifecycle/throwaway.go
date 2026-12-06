package lifecycle

import (
	"context"
	"fmt"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/standdown"
)

// ThrowawayDir is the folder an instance of kind starts in, its own under
// project's agents folder and never the folder the roster lives in (#3584).
// An instance's worktree is not made (G-086), so a kind that wants one is
// refused.
func ThrowawayDir(d paths.Dirs, project, home, name, kind string, worktree bool) (string, error) {
	if worktree {
		return "", fmt.Errorf("kind %s has worktree = true, and this skein does not make an instance's worktree (G-086)", kind)
	}
	return d.AgentDir(project, home, name, "")
}

// Unsaved is what a close of the session working in dir is refused over, and
// the state it read: standdown.UnsavedIn, where made says dir is a
// throwaway's, which skein made for it (#3584).
func Unsaved(ctx context.Context, dir string, made bool, read standdown.Reader) (string, standdown.State) {
	return standdown.UnsavedIn(ctx, dir, made, read)
}
