// Package standdown is what a stand-down's close is refused over: the
// check for unsaved work in an agent's worktree, and its words (R3).
//
// A stop asks for the stand-down, waits for the session to be idle with
// the request delivered (internal/facts/marks keeps the request and its
// marks), then reads the worktree. A dirty tree, unpushed commits, or a
// tree it could not read are refused, with what is unsaved, and the agent
// is left running. Only then does the launcher close it, and the request
// goes.
package standdown

import (
	"context"
	"errors"
	"fmt"

	"github.com/dustin/go-humanize/english"

	"github.com/birdtable/skein/internal/adapters/gitread"
)

// Unsaved is what a close is refused over, read from the worktree's git:
// "" for a clean, pushed tree. A count that could not be read is unsaved,
// never clean.
func Unsaved(st gitread.State, err error) string {
	switch {
	case err != nil:
		return "the worktree could not be read: " + err.Error()
	case st.Dirty == nil:
		return "the worktree's changes could not be read"
	case *st.Dirty > 0 && st.Unpushed != nil && *st.Unpushed > 0:
		return fmt.Sprintf("%s and %s on %s", english.Plural(*st.Dirty, "changed path", "changed paths"), english.Plural(*st.Unpushed, "commit not pushed", "commits not pushed"), st.Branch)
	case *st.Dirty > 0:
		return english.Plural(*st.Dirty, "changed path", "changed paths") + " not committed"
	case st.Unpushed == nil:
		why := st.Why
		if why == "" {
			why = "what is unpushed could not be read"
		}
		return why
	case *st.Unpushed > 0:
		return english.Plural(*st.Unpushed, "commit", "commits") + " on " + st.Branch + " not pushed"
	}
	return ""
}

// UnsavedIn is what a close of the session working in dir is refused over
// (Unsaved), and the state it read. A folder skein made for a
// throwaway, with no git repository in it or above it, holds nothing of
// anyone's to save; any folder git holds still counts its files, and one git
// cannot be read in still refuses (R3).
func UnsavedIn(ctx context.Context, dir string, made bool, read Reader) (string, State) {
	st, err := read(ctx, dir)
	if made {
		if _, top := gitread.Toplevel(ctx, dir); errors.Is(top, gitread.ErrNotARepo) {
			return "", st
		}
	}
	return Unsaved(st, err), st
}

// State is what a worktree's git holds, as gitread read it.
type State = gitread.State

// Reader reads a worktree's State.
type Reader func(ctx context.Context, dir string) (State, error)
