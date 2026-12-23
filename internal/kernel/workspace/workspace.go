// Package workspace is the folder a start needs, as it crosses the layers:
// decided in internal/app/lifecycle, made by a launcher
// that makes its own or through GitWrite. It imports nothing of skein's.
// kernel/spec is at the kernel's size, so the slot has its own package.
package workspace

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

// A Workspace is what an agent needs before its runtime can start: a
// folder of its own on a branch of its own, from a repo the roster names.
type Workspace struct {
	Project string `json:"project"`
	Agent   string `json:"agent"`
	Repo    string `json:"repo"` // owner/name
	// Main is the repo's main clone on this machine.
	Main string `json:"main"`
	// Dir is the agent's folder, and Branch the branch it is made on.
	Dir    string `json:"dir"`
	Branch string `json:"branch"`
	// Seat is the launcher's own place for the agent (a Superset workspace),
	// "" where the roster names none; Instance is the
	// throwaway of a kind this request is for, "" for a named agent. Neither
	// changes the folder or the branch: the agent's name does.
	Seat     string `json:"seat,omitempty"`
	Instance string `json:"instance,omitempty"`
	// Base is where the folder is checked out from, as the plan names it:
	// origin's default branch for a new branch, the branch itself for one
	// that is there already.
	Base Ref `json:"base"`
	// New is a branch that is not there yet, made at Base. An existing one,
	// the clone's or origin's, is checked out with its commits.
	New bool `json:"new"`
}

// A Clone is a repo's main clone, made where it is missing: from URL, by
// the machine's own git login, into Dir.
type Clone struct {
	Repo string `json:"repo"` // owner/name
	URL  string `json:"url"`
	Dir  string `json:"dir"`
}

// An Include is the ignored files copied from a main clone into an
// agent's folder: Files, relative to both, or nil where the
// clone was not there to read when the plan was made.
type Include struct {
	Main  string   `json:"main"`
	Dir   string   `json:"dir"`
	Files []string `json:"files"`
}

// An Arm is a repo's main clone armed with its hooks: Folder,
// the hooks folder, installed from From, origin's default branch, into the
// clone's git dir, with core.hooksPath pointed there, which its worktrees
// share. Folder is "" where the clone was not there to read when the plan
// was made: Setting, the roster's hooks for the repo, is decided again then.
type Arm struct {
	Repo    string `json:"repo"` // owner/name
	Main    string `json:"main"`
	Folder  string `json:"folder"`
	From    string `json:"from"`
	Setting string `json:"setting,omitempty"`
}

// HooksNone is a repo whose hooks skein neither arms nor reads.
const HooksNone = "none"

// HookTools are the hook managers a repo's hooks may come from. skein
// never runs one, nor a package install to get it: it reads and reports.
func HookTools() []string { return []string{"lefthook", "husky", "pre-commit", "overcommit"} }

// HooksDetected are the folders skein arms, the first origin's default
// branch holds, where the roster sets no hooks for a repo.
func HooksDetected() []string { return []string{"hooks", ".githooks"} }

// ArmedFolder is the folder of a clone's common git folder its hooks are
// armed into, which its worktrees share.
const ArmedFolder = "hatch-hooks"

// HooksFolder is whether h is a folder hatch arms: relative to the top of
// the tree, clean, with / and no .., and not the top itself.
func HooksFolder(h string) bool {
	return h != "." && filepath.IsLocal(h) && filepath.ToSlash(filepath.Clean(h)) == h && !strings.Contains(h, `\`)
}

// A Ref is a branch by its name and the commit it was at when read.
type Ref struct {
	Name   string `json:"name"`
	Commit string `json:"commit"`
}

// Provided is what a provider did, for the ledger.
type Provided struct {
	Dir, Branch string
	// Made is a folder that was not there before.
	Made bool
}

// A FileCommit is a commit of named files and nothing else.
type FileCommit struct {
	// Dir is a folder of the work tree, Files are the files by their paths from
	// it, with /, and Message is what the commit says.
	Dir     string
	Files   []string
	Message string
	// Head reads the commit Dir's branch is at, "" for one with none yet: the
	// writer reads nothing.
	Head func(ctx context.Context) (string, error)
	// Limit is how long it may take, the writer's own where it is 0.
	Limit time.Duration
}

// GitWrite is skein's one effector that writes with git. Its verbs add,
// move a clean checkout forward, and take away a clean worktree skein
// added, never forced (R3, R8).
type GitWrite interface {
	// Clone makes dir a clone of url, with the login the machine already
	// has: never a prompt, never a credential of skein's (R6).
	Clone(ctx context.Context, url, dir string) error
	// WorktreeAdd makes dir a worktree of main on branch: a new branch at
	// base when create, else the branch the clone or origin has.
	WorktreeAdd(ctx context.Context, main, dir, branch string, base Ref, create bool) error
	// Include copies each of files from main into dir where dir lacks it,
	// and says which it copied: an ignored file, so git status stays clean.
	Include(ctx context.Context, main, dir string, files []string) ([]string, error)
	// FastForward moves clone's checkout of branch to origin's, as git
	// merge --ff-only does, once: ErrLocked while another git holds lock,
	// the clone's index.lock, which it never removes: the roster's clone
	// only, read behind and with nothing of its own in the way.
	FastForward(ctx context.Context, clone, branch, lock string) error
	// UnflipBare sets clone's core.bare back to false, once: ErrLocked
	// while another git holds lock, the clone's config.lock, which it
	// never removes. A fleet clone with a work tree that was written bare,
	// read so just before, and nothing else of its config.
	UnflipBare(ctx context.Context, clone, lock string) error
	// Flipped is whether clone has a work tree and git reads it bare:
	// core.bare=true, which UnflipBare repairs. A read, false where the
	// clone can't be read.
	Flipped(ctx context.Context, clone string) bool
	// WorktreeRemove takes away dir, a worktree of main, as git worktree
	// remove does, never forced: git refuses a tree with a changed or
	// untracked file, a locked one and the main clone, and leaves it as it
	// is. Whether dir is skein's to remove is lifecycle's (RetireWorktree).
	WorktreeRemove(ctx context.Context, main, dir string) error
	// Commit commits c's files and nothing else, as the person: their name,
	// their signing and the repo's hooks. It pushes nothing. The app calls it on
	// a person's key alone, for the files a new fleet wrote.
	Commit(ctx context.Context, c FileCommit) error
}

// ErrLocked is a write that did not run because another git holds the
// repository's lock: tried again later, the lock left as it is.
var ErrLocked = errors.New("another git holds its lock")

// A Runner runs one git command line and returns what it printed: the
// adapter's own, or a test's that records and runs nothing.
type Runner func(ctx context.Context, argv []string) ([]byte, error)

// BareLine is the finding for a flipped clone (GitWrite.Flipped), as one
// line: the clone, what wrote it and the command that repairs it.
func BareLine(clone string) string {
	return fmt.Sprintf("clone %s has core.bare=true but a work tree, which a hook or test running git init under the push's GIT_DIR writes; `git -C %s config core.bare false` repairs it", clone, clone)
}

// BareLock is the lock a write of the clone's config takes: config.lock in
// its .git folder, which a repair never removes and never writes over.
func BareLock(clone string) string { return filepath.Join(clone, ".git", "config.lock") }

// A Setup is a repo's setup step run beside an agent's session at the
// start that made its worktree, Dir: the step itself is read from the
// roster by the run.
type Setup struct {
	Project string `json:"project"`
	Agent   string `json:"agent"`
	Repo    string `json:"repo"` // owner/name
	Dir     string `json:"dir"`
}
