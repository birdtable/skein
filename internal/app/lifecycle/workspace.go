// Package lifecycle is the application layer's part for what a start needs before it
// runs. Today that is the agent's folder: whether it is
// there, and how it is made when it is not, and the notes held for a session
// that has not bound yet. The folder's reads are handed in, the inbox
// is read here, and the write is a launcher's or GitWrite's, never this
// package's.
package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/birdtable/go-files/confine"

	"github.com/birdtable/skein/internal/kernel/access"
	"github.com/birdtable/skein/internal/kernel/workspace"
)

// Found is what is at a folder's path.
type Found int

// What may be there: nothing, a file, a folder that is no git checkout, a
// clone of its own, a worktree of the main clone, and one of another clone.
const (
	Missing Found = iota
	File
	Folder
	Clone
	WorktreeOfMain
	WorktreeElse
)

// A Worktree is one of a clone's checkouts: its folder and its branch.
type Worktree struct{ Dir, Branch string }

// Reads is what deciding a folder reads of the disk and of a main clone
// (gitread's).
type Reads interface {
	// Look is what is at dir, as a checkout of main or not.
	Look(main, dir string) (Found, error)
	// FetchIfOld updates main's remote refs unless it fetched within age.
	FetchIfOld(ctx context.Context, main string, age time.Duration, now time.Time) (time.Time, error)
	// Branch is name's commit in main and on origin, "" where it is not.
	Branch(ctx context.Context, main, name string) (local, remote string, err error)
	// Default is origin's default branch, as origin/main, and its commit,
	// both "" when main names none.
	Default(ctx context.Context, main string) (workspace.Ref, error)
	// Worktrees are main's checkouts and the branch each has out.
	Worktrees(ctx context.Context, main string) ([]Worktree, error)
	// Included is the ignored files main's .worktreeinclude names.
	Included(ctx context.Context, main string) ([]string, error)
	// Ignored is what git ignores in the worktree dir.
	Ignored(ctx context.Context, dir string) ([]string, error)
	// Absent is each of files, relative to dir, that dir lacks.
	Absent(dir string, files []string) []string
}

// FetchAge is how recent a clone's fetch must be for a new branch to start
// from what it holds: agents starting at once make one fetch between them.
const FetchAge = 5 * time.Minute

// A Want is an agent's folder as the roster places it.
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
	// Adopted is a dir the roster names itself (an agent's dir): used, never made.
	Adopted bool
	// URL is where Main is cloned from when it is missing.
	URL string
}

// A Need is what a start needs for its folder: Clone, the main clone first
// where it is missing, then Make, nil when nothing, or Blocked, why the
// start cannot go, with nothing written. A Make after a Clone has no Base:
// what it is made from is decided again once the clone is there.
//
// Include is the ignored files the folder lacks, copied after it is made:
// nil Files after a Clone, read once the clone is there. Unread is
// why they could not be read; the start goes ahead without them.
type Need struct {
	Clone   *workspace.Clone
	Make    *workspace.Workspace
	Include *workspace.Include
	Unread  string
	Blocked string
	// Denied is the reading of a repo whose fetch git refused for want of a
	// login: the git-login finding, worded by the caller.
	Denied *access.Access
}

// Decide is what w needs, case by case:
//   - an agent with no repository, or a dir the roster adopted, needs nothing
//     here: the start reads its folder as it always has;
//   - a folder there that is a worktree of the main clone, or a clone of its
//     own, is used as it is;
//   - a path there that is a file, a folder that is no checkout, or a
//     worktree of another clone is blocked;
//   - a missing folder whose main clone is missing too needs the clone
//     first, and is decided again once it is there; one whose main
//     clone is there and not a clone is blocked, as is one not under the
//     agents folder, or whose branch is out in another folder;
//   - else it is made: on the branch the clone or origin has, with its
//     commits, or a new one at origin's default branch, fetched first, so the
//     plan can name the commit;
//   - a folder made, or there as the main clone's worktree, gets the ignored
//     files .worktreeinclude names that it lacks.
func Decide(ctx context.Context, r Reads, w Want, now time.Time) Need {
	n, found := place(ctx, r, w, now)
	switch {
	case n.Blocked != "":
		return n
	case n.Clone != nil:
		n.Include = &workspace.Include{Main: w.Main, Dir: w.Dir}
		return n
	case n.Make == nil && found != WorktreeOfMain:
		return n
	}
	files, err := r.Included(ctx, w.Main)
	if err != nil {
		n.Unread = fmt.Sprintf("%s's .worktreeinclude could not be read (%v): %s starts without its ignored files", w.Repo, err, w.Agent)
		return n
	}
	if n.Make == nil {
		files = r.Absent(w.Dir, files)
	}
	if len(files) > 0 {
		n.Include = &workspace.Include{Main: w.Main, Dir: w.Dir, Files: files}
	}
	return n
}

// place is Decide's folder, and what was found at its path.
func place(ctx context.Context, r Reads, w Want, now time.Time) (Need, Found) {
	if w.Repo == "" || w.Adopted {
		return Need{}, Missing
	}
	shown := Shown(w.Dir)
	blocked := func(format string, a ...any) (Need, Found) { return Need{Blocked: fmt.Sprintf(format, a...)}, Missing }
	found, err := r.Look(w.Main, w.Dir)
	switch {
	case err != nil:
		return blocked("could not read %s: %v", w.Dir, err)
	case found == File:
		return blocked("%s is a file, not a worktree of %s: nothing written", shown, w.Main)
	case found == Folder:
		return blocked("%s exists and is not a worktree of %s: nothing written", shown, w.Main)
	case found == WorktreeElse:
		return blocked("%s is a worktree of another clone, not of %s: nothing written", shown, w.Main)
	case found != Missing:
		return Need{}, found
	}
	m, err := r.Look("", w.Main)
	switch {
	case err != nil:
		return blocked("could not read %s's main clone %s: %v", w.Repo, w.Main, err)
	case m == Missing && w.URL != "":
		if why := outside(w); why != "" {
			return blocked("%s", why)
		}
		return Need{Clone: &workspace.Clone{Repo: w.Repo, URL: w.URL, Dir: w.Main},
			Make: &workspace.Workspace{Project: w.Project, Agent: w.Agent, Repo: w.Repo, Main: w.Main, Dir: w.Dir, Branch: w.Branch}}, Missing
	case m == Missing:
		return blocked("%s has no main clone at %s, and no URL to clone it from: nothing written", w.Repo, w.Main)
	case m != Clone:
		return blocked("%s is not a clone of %s, so no worktree is added from it: nothing written", w.Main, w.Repo)
	}
	if why := outside(w); why != "" {
		return blocked("%s", why)
	}
	unread := func(what string, err error) (Need, Found) {
		return blocked("could not read %s in %s: %v", what, w.Main, err)
	}
	wts, err := r.Worktrees(ctx, w.Main)
	if err != nil {
		return unread("its worktrees", err)
	}
	for _, wt := range wts {
		if wt.Branch == w.Branch {
			return blocked("%s is checked out in %s: nothing written", w.Branch, wt.Dir)
		}
	}
	ws := workspace.Workspace{Project: w.Project, Agent: w.Agent, Repo: w.Repo, Main: w.Main, Dir: w.Dir, Branch: w.Branch}
	local, _, err := r.Branch(ctx, w.Main, w.Branch)
	if err != nil {
		return unread("the branch "+w.Branch, err)
	}
	if local != "" {
		ws.Base = workspace.Ref{Name: w.Branch, Commit: local}
		return Need{Make: &ws}, Missing
	}
	// A fetch that fails leaves the clone as it was, and the plan names the
	// commit it starts from either way.
	// One that git refused for want of a login is the git-login finding.
	if _, ferr := r.FetchIfOld(ctx, w.Main, FetchAge, now); errors.Is(ferr, access.ErrDenied) {
		var ref access.Refusal
		if errors.As(ferr, &ref) {
			a := ref.Reading(w.Repo)
			return Need{Denied: &a}, Missing
		}
	}
	_, remote, err := r.Branch(ctx, w.Main, w.Branch)
	if err != nil {
		return unread("origin's "+w.Branch, err)
	}
	if remote != "" {
		ws.Base = workspace.Ref{Name: "origin/" + w.Branch, Commit: remote}
		return Need{Make: &ws}, Missing
	}
	base, err := r.Default(ctx, w.Main)
	if err != nil {
		return unread("origin's default branch", err)
	}
	if base.Name == "" {
		return blocked("%s names no default branch (origin/HEAD), so a new branch has nowhere to start: nothing written", w.Main)
	}
	ws.Base, ws.New = base, true
	return Need{Make: &ws}, Missing
}

// outside is why w.Dir is not a folder skein may make: one under the
// agents folder, not the main clone and not inside it.
func outside(w Want) string {
	var got [3]string
	for i, p := range []string{w.Agents, w.Dir, w.Main} {
		r, err := Resolved(p)
		if err != nil {
			return fmt.Sprintf("cannot tell where %s is (%v): nothing written", p, err)
		}
		got[i] = r
	}
	agents, dir, main := got[0], got[1], got[2]
	if rel, err := filepath.Rel(agents, dir); err != nil || rel == "." || strings.HasPrefix(rel, "..") {
		return fmt.Sprintf("a workspace is made only under %s, and %s is not: nothing written", w.Agents, w.Dir)
	}
	if rel, err := filepath.Rel(main, dir); err == nil && !strings.HasPrefix(rel, "..") {
		return fmt.Sprintf("%s is inside %s's main clone %s, which no agent works in: nothing written", w.Dir, w.Repo, w.Main)
	}
	return ""
}

// Resolved is p by its real path, each link followed one hop at a time, a
// .. walked over the part that exists as the system walks it, and the part
// not made yet kept as written under it: /tmp is /private/tmp on macOS,
// and an agent's folder not made yet in a clone reached through a
// link is still in that clone. What it cannot read is an error,
// never the spelling: a folder it may not read, a loop of links,
// and a .. among the names not made yet, which a link made there later
// would lead elsewhere. Each guard that compares folders refuses on it.
func Resolved(p string) (string, error) {
	if !filepath.IsAbs(p) {
		wd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		p = wd + string(filepath.Separator) + p // not filepath.Abs, which cleans a .. by its spelling
	}
	return confine.Resolve(p)
}

// SameFolder is whether a and b are one folder by Resolved: a macOS temp
// folder is /var under one name and /private/var under another. Two names
// still apart are one folder where the system says so, as C:\Fleet and
// c:\fleet are. A side it cannot resolve or look at is an error, never "the
// same" or "another".
func SameFolder(a, b string) (bool, error) {
	ra, err := Resolved(a)
	if err != nil {
		return false, err
	}
	rb, err := Resolved(b)
	if err != nil || ra == rb {
		return err == nil, err
	}
	var at [2]os.FileInfo
	for i, p := range []string{ra, rb} {
		if at[i], err = os.Stat(p); errors.Is(err, fs.ErrNotExist) {
			return false, nil // a folder not made yet is known by its name alone
		} else if err != nil {
			return false, err
		}
	}
	return os.SameFile(at[0], at[1]), nil
}

// MaybeSame is whether a and b may be one folder: the same by SameFolder, or
// not known to be another. A guard that must not touch b's folder when it
// is a asks it, so a folder it can't resolve stays untouched.
func MaybeSame(a, b string) bool {
	same, err := SameFolder(a, b)
	return same || err != nil
}

// Inside is dir's path under folder, by Resolved, and whether it is folder
// or under it; an error where either can't be resolved.
func Inside(folder, dir string) (rel string, inside bool, err error) {
	rf, err := Resolved(folder)
	if err != nil {
		return "", false, err
	}
	rd, err := Resolved(dir)
	if err != nil {
		return "", false, err
	}
	rel, err = filepath.Rel(rf, rd)
	return rel, err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)), err
}

// MaybeWithin is whether dir may be folder or under it: Inside, or not
// known to be outside, so a guard keeps a folder it can't place.
func MaybeWithin(folder, dir string) bool {
	_, inside, err := Inside(folder, dir)
	return inside || err != nil
}

// CloneNeed is what a folder a roster names as one of its repos' clones
// (an add_dirs folder) needs: the clone where it is missing, nothing
// where it is there.
func CloneNeed(r Reads, repo, url, dir string) (*workspace.Clone, error) {
	f, err := r.Look("", dir)
	if err != nil || f != Missing {
		return nil, err
	}
	return &workspace.Clone{Repo: repo, URL: url, Dir: dir}, nil
}

// IncludeLine is the include action's reason: "2 ignored files into
// agents/builder-2 (.env, .npmrc)".
func IncludeLine(in workspace.Include) string {
	if in.Files == nil {
		return fmt.Sprintf("the ignored files .worktreeinclude names, if any, into %s, once cloned", Shown(in.Dir))
	}
	files := "files"
	if len(in.Files) == 1 {
		files = "file"
	}
	return fmt.Sprintf("%d ignored %s into %s (%s)", len(in.Files), files, Shown(in.Dir), strings.Join(in.Files, ", "))
}

// CloneLine is the clone action's reason: "me/acme into repos/me/acme from
// https://github.com/me/acme, with the machine's git login", its folder
// shown under home.
func CloneLine(c workspace.Clone, home string) string {
	dir := c.Dir
	if rel, err := filepath.Rel(home, dir); err == nil && !strings.HasPrefix(rel, "..") {
		dir = rel
	}
	return fmt.Sprintf("%s into %s from %s, with the machine's git login", c.Repo, dir, c.URL)
}

// Shown is a folder as the plan names it: agents/builder-2.
func Shown(dir string) string {
	return filepath.Join(filepath.Base(filepath.Dir(dir)), filepath.Base(dir))
}

// Line is the worktree action's reason, the plan's words for w:
// "agents/builder-2 on skein/builder-2 from origin/main 3f2a9c1".
func Line(w workspace.Workspace) string {
	if w.Base.Name == "" {
		return fmt.Sprintf("%s on %s, from what origin has once cloned", Shown(w.Dir), w.Branch)
	}
	at := w.Base.Commit
	if len(at) > 7 {
		at = at[:7]
	}
	if !w.New {
		return fmt.Sprintf("%s on %s, its commits kept, from %s %s", Shown(w.Dir), w.Branch, w.Base.Name, at)
	}
	return fmt.Sprintf("%s on %s from %s %s", Shown(w.Dir), w.Branch, w.Base.Name, at)
}
