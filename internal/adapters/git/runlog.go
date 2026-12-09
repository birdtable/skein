package git

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	slash "path"
	"path/filepath"
	"strings"

	"github.com/birdtable/go-gitrun/gitrun"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// CommitLine fetches origin's branch into l's clone and commits its line,
// appended to its file, a Markdown file in its runs folder, onto the commit just fetched: the commit's name and the one it
// sits on. It reads nothing of the clone's own checkout and moves no ref of
// it, its branch, its index and its files as they were, so a clone that is
// behind, or has changes of its own, never puts them in the commit. A file
// origin lacks is made with the line alone; one that does not end in a line
// break gains one before the line. The commit is unpushed: a caller pushes it
// by its name, and on a push refused as not a fast-forward calls this again.
// A file outside runs, or not a .md file in it, is refused before git runs,
// so the commit changes the run log and nothing else of the repo (#4694).
func (w Writer) CommitLine(ctx context.Context, l spec.RunLogLine) (commit, base string, err error) {
	clone, branch, file, line := l.Clone, l.Branch, l.File, l.Text
	if err := InRuns(l.Runs, file); err != nil {
		return "", "", err
	}
	switch {
	case strings.ContainsAny(line, "\n\r"):
		return "", "", errors.New("a run log's line holds no line break")
	case strings.TrimSpace(line) == "":
		return "", "", errors.New("a run log's line is empty")
	}
	c, err := path(clone)
	if err != nil {
		return "", "", err
	}
	if err := fetchBranch(ctx, c.String(), branch); err != nil {
		return "", "", err
	}
	g, err := git()
	if err != nil {
		return "", "", err
	}
	tracking := "refs/remotes/origin/" + branch
	if base, err = g.Resolve(ctx, c.String(), tracking); err != nil {
		return "", "", fmt.Errorf("origin's %s, just fetched: %w", branch, err)
	}
	was, err := g.Blob(ctx, c.String(), base, file)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", "", fmt.Errorf("%s at origin's %s: %w", file, branch, err)
	}
	if len(was) > 0 && was[len(was)-1] != '\n' {
		was = append(was, '\n')
	}
	blob, err := writeIn(ctx, "hash-object", c.String(), gitrun.Verb{Name: "hash-object", Args: words("hash-object", "-w", "--stdin"), Stdin: true, NoAccount: true},
		gitrun.Input{Stdin: append(was, line+"\n"...)})
	if err != nil {
		return "", "", err
	}
	tree, err := treeWith(ctx, g, c.String(), base, file, strings.TrimSpace(string(blob)))
	if err != nil {
		return "", "", err
	}
	if commit, err = g.CommitTree(ctx, c.String(), tree, base, l.Message); err != nil {
		return "", "", err
	}
	return commit, base, nil
}

// InRuns is nil for file, a path of a tree, that is a .md file below the
// runs folder runs, and says why for any other: a path that leaves it, one
// with a dot segment, an absolute one, or a folder of the repo's top.
func InRuns(runs, file string) error {
	runs = strings.Trim(runs, "/")
	switch {
	case runs == "" || runs == "." || slash.Clean(runs) != runs || strings.HasPrefix(runs, ".."):
		return fmt.Errorf("%q is not a runs folder below the repo's top", runs)
	case slash.Clean(file) != file || slash.IsAbs(file) || !strings.HasPrefix(file, runs+"/") || slash.Ext(file) != ".md":
		return fmt.Errorf("%q is not a run log in %s: a run-log line writes only a .md file there", file, runs)
	}
	return nil
}

// fetchBranch fetches origin's branch into clone, which moves its
// remote-tracking ref and nothing of the clone's own.
func fetchBranch(ctx context.Context, clone, branch string) error {
	b, err := gitrun.Rev().Value(branch)
	if err != nil {
		return err
	}
	v := gitrun.Verb{Name: "fetch-branch", Args: append(words("fetch", "--quiet", "--no-tags", "--", "origin"), gitrun.Slot(gitrun.Rev())),
		Transports: transports(), Login: true}
	return write(ctx, "fetch of origin's branch", clone, v, loginEnv(), b)
}

// treeWith is the tree of base with file's content blob, written through an
// index of its own in the machine's temp, so the clone's index is never read
// or written.
func treeWith(ctx context.Context, g *gitrun.Git, clone, base, file, blob string) (string, error) {
	dir, err := os.MkdirTemp("", "skein-runlog-")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.RemoveAll(dir) }() //nolint:errcheck // a temp folder of the machine's: one left behind costs nothing
	index := filepath.Join(dir, "index")
	in, err := gitrun.Path().Value(index)
	if err != nil {
		return "", err
	}
	at, err := gitrun.Rev().Value(base)
	if err != nil {
		return "", err
	}
	read := gitrun.Verb{Name: "read-tree", Args: append(words("read-tree"), gitrun.Slot(gitrun.Rev())), Index: true, NoAccount: true}
	if _, err := writeIn(ctx, "read-tree", clone, read, gitrun.Input{Index: in}, at); err != nil {
		return "", err
	}
	add := gitrun.Verb{Name: "update-index", Args: words("update-index", "--add", "--index-info"), Index: true, Stdin: true, NoAccount: true}
	if _, err := writeIn(ctx, "update-index", clone, add, gitrun.Input{Index: in, Stdin: []byte("100644 " + blob + "\t" + file + "\n")}); err != nil {
		return "", err
	}
	return g.WriteTree(ctx, clone, index)
}
