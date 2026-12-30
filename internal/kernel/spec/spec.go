// Package spec is what crosses the layers (L0, P12): the values
// every layer may name: Tri, Command, Git and the port values Block,
// Observation and Event (values.go), the launcher's slot (launcher.go),
// and each other slot with its first implementation. It imports only the standard library and the kernel.
package spec

import (
	"context"
	"time"
)

// A Tri is a fact that may not have been read. Unread is never read as no
// (R5).
type Tri int

// The three answers.
const (
	Unread Tri = iota
	No
	Yes
)

// A Command is what a runtime built and a launcher hosts: the program and
// its arguments, the folder it runs in, and what it adds to the environment.
type Command struct {
	Argv []string
	Dir  string
	Env  map[string]string
	// Name is the launcher's name for the session it hosts, "" for the one
	// the launcher gives it.
	Name string
	// Flags are the names of the flags the runtime put in Argv, in order,
	// each once, never a value (R6): the start records them in the agent's
	// started file, so a change in the runtime's behaviour can be traced to
	// a start (G-052).
	Flags []string
}

// A Git reads what a main clone's remote holds on its default branch, and
// a worktree's own state. The fetch, and the git it runs, are the reader's;
// what holds a Git parses the bytes it hands back.
type Git interface {
	// FetchIfOld fetches the clone's remote refs unless it fetched within
	// age, and says when it last fetched: zero when it never has.
	FetchIfOld(ctx context.Context, clone string, age time.Duration, now time.Time) (time.Time, error)
	// Files are the paths under dir on the default branch.
	Files(ctx context.Context, clone, dir string) ([]string, error)
	// Show is one file on the default branch.
	Show(ctx context.Context, clone, file string) ([]byte, error)
	// Blobs are the files under dir on the default branch, each with its
	// blob id: a file whose id is the same has the same bytes.
	Blobs(ctx context.Context, clone, dir string) (map[string]string, error)
	// Blame is one file on the default branch, each line with the time
	// the commit that last wrote it was committed.
	Blame(ctx context.Context, clone, file string) ([]Blamed, error)
	// Status is the worktree at dir as git status reads it, changing
	// nothing. A count it could not read is nil, never 0, and a tree it
	// could not read at all is an error with no count: unread is never
	// clean (R3, R5).
	Status(ctx context.Context, dir string) (Worktree, error)
	// NoRemote are the paths the commits a push from dir would carry
	// change: since its upstream, or since the default branch when it has
	// none.
	NoRemote(ctx context.Context, dir string) ([]string, error)
	// Root is the root of dir's repository: the main checkout's, for a
	// worktree wherever it sits, which a runtime keys a folder's trust on.
	Root(ctx context.Context, dir string) (string, error)
	// LastCommit is the last commit on the HEAD of the repository at dir
	// that changed any of paths, each a file or folder under dir, and
	// whether the worktree and index still hold HEAD's content at every
	// one of them. A history that never changed one of them is an error,
	// never "".
	LastCommit(ctx context.Context, dir string, paths []string) (LastCommit, error)
}

// A HeldReader is a Git that remembers which repositories hold commits no
// remote has. HeldStatus answers for one of those as Status last did, until
// the repository moves; for any other it is Status. Its answer may keep a
// folder and never have it deleted.
type HeldReader interface {
	HeldStatus(ctx context.Context, dir string) (Worktree, error)
}

// A LastCommit is the commit a read found by its full object name, and
// whether what a person would read at its paths is what it holds: Clean is
// No when one of them is changed, staged or new since HEAD, and the commit
// then does not name what is on disk; Unread when that was not read (R5).
type LastCommit struct {
	SHA   string
	Clean Tri
}

// A Worktree is one worktree's state: its branch, how many paths are dirty
// and how many commits no remote holds. A count that was not read is nil
// (R5).
type Worktree struct {
	Branch   string
	Dirty    *int
	Unpushed *int
	// Paths are the first dirty paths as git status names them, so a
	// refusal can say what is unsaved (R3).
	Paths []string
	// Why says what was not read, "" when all of it was.
	Why string
}

// Clean is whether nothing in the tree is unsaved: Yes only when both
// counts were read and are 0, No when either is above 0, and Unread
// while either was not read. R3 stops only on Yes.
func (w Worktree) Clean() Tri {
	switch {
	case w.Dirty != nil && *w.Dirty > 0, w.Unpushed != nil && *w.Unpushed > 0:
		return No
	case w.Dirty == nil || w.Unpushed == nil:
		return Unread
	}
	return Yes
}

// A Blamed line is one line of a file and when the commit that last wrote
// it was committed.
type Blamed struct {
	Text string
	At   time.Time
}
