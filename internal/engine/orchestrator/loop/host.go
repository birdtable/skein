package loop

// What making an agent's folder asks of the Host, as ports the command
// hands in: the folder code imports none of it.

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/kernel/access"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/workspace"
)

// A Want is the folder one start needs: lifecycle's, field for field.
type Want struct {
	Project, Agent string
	// Repo is owner/name, "" for an agent with no repository.
	Repo string
	// Main is the repository's main clone, and Dir the agent's folder.
	Main, Dir string
	// Branch is the branch the folder is made on.
	Branch string
	// Agents is the project's agents folder: the one place skein makes one.
	Agents string
	// Adopted is a dir the roster names itself: used, never made.
	Adopted bool
	// URL is where Main is cloned from when it is missing.
	URL string
}

// A Need is what is missing of a Want: lifecycle's, field for field.
type Need struct {
	Clone   *workspace.Clone
	Make    *workspace.Workspace
	Include *workspace.Include
	Unread  string
	Blocked string
	// Denied is the reading of a repo whose fetch git refused for want of a
	// login.
	Denied *access.Access
}

// A FolderHost reads and makes folders on the machine an agent starts on.
type FolderHost interface {
	// Remote is whether agent's launcher makes its folder on a machine of
	// its own, and on is that launcher's name.
	Remote(agent string) (on string, remote bool)
	Decide(ctx context.Context, w Want, now time.Time) Need
	// CloneNeed is the clone of repo into dir, nil when it is there.
	CloneNeed(repo, url, dir string) (*workspace.Clone, error)
	// Provide makes w by the agent's launcher: spec.ErrNotSupported where
	// that launcher makes none.
	Provide(ctx context.Context, w workspace.Workspace) error
	// Included are the ignored files main's clone names to copy, and Absent
	// those of files dir does not hold.
	Included(ctx context.Context, main string) ([]string, error)
	Absent(dir string, files []string) []string
	// ArmStep is the arming main needs, nil when it needs none, and what
	// could not be read.
	ArmStep(ctx context.Context, repo, main, hooks string) (*workspace.Arm, string)
}

// FolderWords are the plan's lines for a folder's steps.
type FolderWords interface {
	CloneLine(c workspace.Clone, home string) string
	WorktreeLine(w workspace.Workspace) string
	IncludeLine(in workspace.Include) string
	ArmLine(a workspace.Arm) string
}

// A Reach says whether the machine's git login blocks a start, reading each
// repo once.
type Reach interface {
	Blocked(ctx context.Context, denied *access.Access, cs []*workspace.Clone) (line, id string)
}

// Logins are the two login findings, each made fresh for one plan.
type Logins interface {
	Reach() Reach
	// SignIn says why a start in a config home is blocked, "" when it is
	// not, reading each home once.
	SignIn() func(spec.Home) (line, id string)
}
