package initfleet

// The one commit skein offers: a new fleet's own files, on a person's key in
// the app and nowhere else (operator, 23 Dec 2026). It is refused, with the lines
// to type, wherever it could take in or sit on work that is not setup's.

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/birdtable/skein/internal/facts/starterfile"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// CommitMessage is what the commit of a new fleet says.
const CommitMessage = "Add a skein fleet"

// Commits is the git a new fleet's commit goes through.
type Commits struct {
	// Agent is the agent whose session the app runs in, "" for a person's.
	Agent string
	// Untouched is whether git tracks nothing at any of paths, each from dir.
	Untouched func(ctx context.Context, dir string, paths []string) (bool, error)
	// State is what dir's repo is in the middle of.
	State func(ctx context.Context, dir string) (RepoState, error)
	// Make commits files, each from dir, and nothing else, and pushes nothing.
	Make func(ctx context.Context, dir string, files []string, message string) error
}

// A RepoState is what a commit in a repo depends on.
type RepoState struct {
	// Branch is the branch checked out, "" for none, and Main the repo's main one.
	Branch, Main string
	// Underway is what git is in the middle of, as "a merge", or "".
	Underway string
	// Staged is how many paths are staged for the next commit.
	Staged int
}

// runsDir is the run log's folder under the fleet's, with /, as a person is told it.
const runsDir = "docs/runs/"

// Made is a fleet as Apply left it: what is there now, and what is yet to be
// committed.
type Made struct {
	// Dir is its folder, and Agents who it lists, by name.
	Dir    string
	Agents []string
	// AsksTrust is whether Claude asks a person to trust their folders, since a
	// start here writes no trust.
	AsksTrust bool
	// Repo is whether Dir is in a git repo: with none there is nothing to commit.
	Repo spec.Tri
	// Branch is the branch skein offers to commit it on, the repo's main one, and
	// No why it offers none.
	Branch, No string

	files  []wrote // what setup wrote that a commit may take
	theirs bool    // git had one of files before setup, or that was not read
}

// wrote is a file setup wrote, by its path from the fleet's folder, with /.
type wrote struct {
	path string
	body []byte
}

// before is what p will leave in its folder, read while nothing is written: what
// a person had there is told from what setup makes only now.
func (m Maker) before(ctx context.Context, p Plan) (Made, error) {
	made := Made{Dir: p.Dir, Agents: p.Names, AsksTrust: p.AsksTrust,
		files: []wrote{{formation.FileName, p.Body}}}
	for _, name := range slices.Sorted(maps.Keys(p.Kinds)) {
		made.files = append(made.files, wrote{kindsDir + "/" + name, p.Kinds[name]})
	}
	there, err := starterfile.Exists(filepath.Join(p.Dir, "docs", "runs"))
	if err != nil {
		return Made{}, &Failure{Kind: FailRead, Path: filepath.Join(p.Dir, "docs", "runs"), Cause: err}
	}
	if !there {
		made.files = append(made.files, wrote{p.Runlog, []byte(p.Log)})
	}
	if m.RepoAt != nil {
		made.Repo = m.RepoAt(ctx, p.Dir).Is
	}
	if made.Repo == spec.Yes && m.Commits != nil {
		free, err := m.Commits.Untouched(ctx, p.Dir, made.paths())
		made.theirs = err != nil || !free
	}
	return made, nil
}

// paths are the files a commit takes.
func (d Made) paths() []string {
	out := make([]string, len(d.files))
	for i, f := range d.files {
		out[i] = f.path
	}
	return out
}

// Commit commits what setup wrote in d, where whyNot has nothing against it at
// this moment too.
func (m Maker) Commit(ctx context.Context, d Made) error {
	if _, no := m.whyNot(ctx, d); no != "" {
		return errors.New(no)
	}
	return m.Commits.Make(ctx, d.Dir, d.paths(), CommitMessage)
}

// whyNot is the branch a commit of d's files goes on, or why they are not
// skein's to commit. What could not be read is a reason too.
func (m Maker) whyNot(ctx context.Context, d Made) (branch, no string) {
	switch {
	case d.Repo == spec.No:
		return "", "this folder is in no git repo"
	case d.Repo != spec.Yes, m.Commits == nil:
		return "", "git could not be read here"
	case m.Commits.Agent != "":
		return "", "this is " + m.Commits.Agent + "'s session, and only a person commits from the app"
	case d.theirs:
		return "", "git had one of these files before setup, or that could not be read"
	}
	for _, f := range d.files {
		if !starterfile.Holds(filepath.Join(d.Dir, filepath.FromSlash(f.path)), f.body) {
			return "", f.path + " is not as setup wrote it"
		}
	}
	s, err := m.Commits.State(ctx, d.Dir)
	switch {
	case err != nil:
		return "", fmt.Sprintf("git could not be read here (%v)", err)
	case s.Underway != "":
		return "", s.Underway + " is under way in this repo"
	case s.Branch == "":
		return "", "no branch is checked out here"
	case s.Branch != s.Main:
		return "", "this repo is on " + s.Branch + ", not " + s.Main
	case s.Staged == 1:
		return "", "a file of yours is staged for a commit"
	case s.Staged > 1:
		return "", strconv.Itoa(s.Staged) + " files of yours are staged for a commit"
	}
	return s.Branch, ""
}

// What names what a commit of d takes, as the last step says it: the roster,
// how many files of a copied setup's kinds, and the run log's folder where setup
// made it.
func (d Made) What() string {
	kinds, runs := 0, false
	for _, f := range d.files {
		switch {
		case strings.HasPrefix(f.path, kindsDir+"/"):
			kinds++
		case strings.HasPrefix(f.path, runsDir):
			runs = true
		}
	}
	takes := []string{formation.FileName}
	switch {
	case kinds == 1:
		takes = append(takes, "1 file in "+kindsDir+"/")
	case kinds > 1:
		takes = append(takes, strconv.Itoa(kinds)+" files in "+kindsDir+"/")
	}
	if runs {
		takes = append(takes, runsDir)
	}
	last := len(takes) - 1
	if last == 0 {
		return takes[0]
	}
	return strings.Join(takes[:last], ", ") + " and " + takes[last]
}

// Typed are the lines that commit what setup wrote, to type in Dir: two, since
// not every shell joins them. They name each path twice, so what else is staged
// stays out of the commit.
func (d Made) Typed() []string {
	what := formation.FileName
	if len(d.files) > 0 {
		what = strings.Join(d.paths(), " ")
	}
	return []string{"git add " + what, `git commit -m "` + CommitMessage + `" ` + what}
}
