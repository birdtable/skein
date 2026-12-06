// Package location reads each live agent's real worktree for doctor
// (11.5): check sees the folders the config names, and only the
// filesystem shows a worktree that has grown a symlink to the skein
// folder or a copy of a hook directory. Each one is listed with its path
// and the fix, and a clean worktree lists nothing. The walk reads each
// entry as it is (lstat) and never follows a link; a link's target is
// resolved (EvalSymlinks) only to compare it. Each path is named under the
// worktree's folder as the roster gives it, though the walk reads the folder
// it resolves to (a temp or home folder under a link, as macOS's are). What
// could not be read is told as unread, never as clean.
package location

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
)

// MaxEntries is how many entries the walk of one worktree reads before it
// stops.
const MaxEntries = 200_000

// An Agent is a live agent, by name, and its worktree's path.
type Agent struct {
	Name, Worktree string
}

// A Finding is an entry of an agent's worktree that reaches a protected
// folder: its path, what it is, and the fix.
type Finding struct {
	Agent, Path, Text, Fix string
}

// An Unread is a path the walk could not read, and why.
type Unread struct {
	Agent, Path, Why string
}

// A Report is what the walk of every worktree found, and what it could not
// read.
type Report struct {
	Findings []Finding
	Unread   []Unread
}

// A Protected is a folder no worktree may reach, by its name, such as the
// skein folder, and its path.
type Protected struct {
	Name, Path string
}

// Reaches is the name of the first protected folder that target is, holds or
// lies inside, and whether there is one: the roster's location rule (11.5,
// roster.CheckLocation), which the caller hands in, so this package, of
// doctor's domain, imports nothing of the roster's, whose findings already
// read doctor's words.
type Reaches func(target string, protected []Protected) (name string, ok bool)

// A Disk reads what the walk needs beyond filepath's own: a folder's entries
// and a link's text as written. The caller hands in the adapter that reads
// files, so this package opens none itself.
type Disk interface {
	ReadDir(dir string) ([]fs.DirEntry, error)
	Readlink(path string) (string, error)
}

// Check walks each agent's worktree for the protected folders: a symlink
// whose target reaches one, and a folder that is a copy of one (the same
// name and the same entries). Where the worktree itself lies is the
// config's, which check reads.
func Check(disk Disk, reaches Reaches, agents []Agent, protected []Protected) Report {
	held := make([]Protected, 0, len(protected))
	for _, p := range protected {
		if r, err := filepath.EvalSymlinks(p.Path); err == nil {
			p.Path = r // compared as the filesystem names it: /var is /private/var on a Mac
		}
		held = append(held, p)
	}
	c := checker{disk: disk, reaches: reaches, protected: held}
	for _, a := range agents {
		c.walk(a)
	}
	r := c.r
	slices.SortStableFunc(r.Findings, func(x, y Finding) int {
		return cmp.Or(cmp.Compare(x.Agent, y.Agent), cmp.Compare(x.Path, y.Path))
	})
	return r
}

// A checker is one Check's reading: what reads the disk, the rule, the
// protected folders as the filesystem names them, and the report so far.
type checker struct {
	disk      Disk
	reaches   Reaches
	protected []Protected
	r         Report
}

func (c *checker) walk(a Agent) {
	r := &c.r
	root, err := filepath.EvalSymlinks(a.Worktree)
	if err != nil {
		r.Unread = append(r.Unread, Unread{a.Name, a.Worktree, err.Error()})
		return
	}
	shown := func(path string) string { // path under a.Worktree as given, not as resolved
		if rel, err := filepath.Rel(root, path); err == nil {
			return filepath.Join(a.Worktree, rel)
		}
		return path
	}
	n := 0
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			// WalkDir hands an error only for a folder it could not open (or the
			// root it could not lstat): that folder is told as unread and skipped,
			// and the walk goes on through the rest of the worktree.
			r.Unread = append(r.Unread, Unread{a.Name, shown(path), err.Error()})
			return fs.SkipDir
		}
		if n++; n > MaxEntries {
			r.Unread = append(r.Unread, Unread{a.Name, a.Worktree, fmt.Sprintf("stopped at %d entries", MaxEntries)})
			return fs.SkipAll
		}
		switch {
		case path == root:
		case d.Name() == ".git":
			if d.IsDir() {
				return fs.SkipDir
			}
		case d.Type()&fs.ModeSymlink != 0:
			c.link(a.Name, path, shown(path))
		case d.IsDir():
			if c.copied(a.Name, path, shown(path)) {
				return fs.SkipDir
			}
		}
		return nil
	})
	if err != nil && !errors.Is(err, fs.SkipAll) {
		r.Unread = append(r.Unread, Unread{a.Name, a.Worktree, err.Error()})
	}
}

// link lists the symlink at path, named shown, when its target reaches a
// protected folder, once, naming the first it reaches. A dangling link's
// target is read as written.
func (c *checker) link(agent, path, shown string) {
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		raw, rerr := c.disk.Readlink(path)
		if rerr != nil {
			c.r.Unread = append(c.r.Unread, Unread{agent, shown, rerr.Error()})
			return
		}
		if !filepath.IsAbs(raw) {
			raw = filepath.Join(filepath.Dir(path), raw)
		}
		target = raw
	}
	if name, ok := c.reaches(target, c.protected); ok { // one finding a link: the first protected folder it reaches
		c.r.Findings = append(c.r.Findings, Finding{agent, shown,
			fmt.Sprintf("%s's worktree holds a link that reaches %s: %s -> %s (11.5)", agent, name, shown, target),
			"remove the link: rm " + shown})
	}
}

// copied lists the folder at path, named shown, when it is a copy of a
// protected one: the same name and, both non-empty, the same entries by name.
func (c *checker) copied(agent, path, shown string) bool {
	for _, p := range c.protected {
		if filepath.Base(p.Path) != filepath.Base(path) {
			continue
		}
		want, got := c.names(p.Path), c.names(path)
		if len(want) == 0 || !slices.Equal(want, got) {
			continue
		}
		c.r.Findings = append(c.r.Findings, Finding{agent, shown,
			fmt.Sprintf("%s's worktree holds a copy of %s: %s, copied from %s (11.5)", agent, p.Name, shown, p.Path),
			"remove the copy: rm -r " + shown})
		return true
	}
	return false
}

// names are the entries of dir, sorted, or none where it cannot be read.
func (c *checker) names(dir string) []string {
	es, err := c.disk.ReadDir(dir)
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(es))
	for _, e := range es {
		out = append(out, e.Name())
	}
	return out
}
