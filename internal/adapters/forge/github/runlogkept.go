package github

// The run logs' folders at a commit, and what a Reader remembers of them.
// What a commit holds never changes, nor a blob's text, so a write's reads
// ask only for what no earlier read answered: one listing of the runs folder
// says which teams have a folder and what version each day's log is.

import (
	"context"
	"encoding/json"
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// folderShape is jq's cut of the contents API's answer for a folder; a
// file's is no list, and holds no file below it.
const folderShape = `if type=="array" then map({name,type,sha,size}) else [] end`

// fileShape is its cut for one file: a folder's is a list.
const fileShape = `if type=="array" then {type:"dir"} else {type,sha,size} end`

// folderMost is how many entries the contents API lists of a folder: a list
// that long may leave some out.
const folderMost = 1000

// fileEntry is one entry of a folder.
type fileEntry struct {
	Name, Type, SHA string
	Size            int
}

const (
	// branchFor is how long a repo's default branch's name is kept.
	branchFor = time.Hour
	// keptCommits is how many commits' folders are kept, and keptTexts how
	// many logs' texts: past it all are let go and read again.
	keptCommits = 4
	keptTexts   = 8
)

// repoKept is what is remembered of one repo.
type repoKept struct {
	branch   string
	branchAt time.Time
	commits  map[string]*commitKept
}

// commitKept is what is remembered of one commit: its tree, and the folders
// read at it.
type commitKept struct {
	tree    string
	folders map[string][]fileEntry
}

// branch is repo's default branch's name, and whether it was remembered.
func (r Reader) branch(ctx context.Context, repo string) (name string, kept bool, err error) {
	if name = r.kept.branchOf(repo); name != "" {
		return name, true, nil
	}
	if name, err = r.DefaultBranch(ctx, repo); err != nil {
		return "", false, transient(err)
	}
	r.kept.with(repo, func(k *repoKept) { k.branch, k.branchAt = name, time.Now() })
	return name, false, nil
}

// entry is file in repo at commit, false where the commit has none.
func (r Reader) entry(ctx context.Context, repo, file, commit string) (fileEntry, bool, error) {
	dir, name := path.Split(file)
	list, err := r.folder(ctx, repo, strings.TrimSuffix(dir, "/"), commit)
	if err != nil {
		return fileEntry{}, false, err
	}
	for _, e := range list {
		if e.Name == name {
			return e, true, nil
		}
	}
	if len(list) < folderMost {
		return fileEntry{}, false, nil
	}
	out, err := run(ctx, repo+" "+file, "api", contentsURL(repo, file)+"?ref="+commit, "--jq", fileShape)
	if err != nil {
		if strings.Contains(err.Error(), "(HTTP 404)") {
			return fileEntry{}, false, nil
		}
		return fileEntry{}, false, transient(err)
	}
	var e fileEntry
	if err := json.Unmarshal(out, &e); err != nil {
		return fileEntry{}, false, fmt.Errorf("gh answered for %s in %s with no file: %w: %w", file, repo, spec.ErrRunLogTransient, err)
	}
	return e, true, nil
}

// folder is what dir holds in repo at commit: nothing where the commit has
// no such folder, which its parent's list says without a call.
func (r Reader) folder(ctx context.Context, repo, dir, commit string) ([]fileEntry, error) {
	if list, ok := r.kept.folder(repo, commit, dir); ok {
		return list, nil
	}
	list := []fileEntry{}
	out, err := run(ctx, repo+" "+dir, "api", contentsURL(repo, dir)+"?ref="+commit, "--jq", folderShape)
	switch {
	case err != nil && strings.Contains(err.Error(), "(HTTP 404)"):
	case err != nil:
		return nil, transient(err)
	default:
		if err := json.Unmarshal(out, &list); err != nil {
			return nil, fmt.Errorf("gh answered for %s in %s with no list: %w: %w", dir, repo, spec.ErrRunLogTransient, err)
		}
	}
	r.kept.at(repo, commit, func(c *commitKept) { c.folders[dir] = list })
	return list, nil
}

// with is do on what is remembered of repo; a nil memory does nothing.
func (m *memory) with(repo string, do func(*repoKept)) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.repos == nil {
		m.repos = map[string]*repoKept{}
	}
	if m.repos[repo] == nil {
		m.repos[repo] = &repoKept{commits: map[string]*commitKept{}}
	}
	do(m.repos[repo])
}

// at is do on what is remembered of commit in repo.
func (m *memory) at(repo, commit string, do func(*commitKept)) {
	m.with(repo, func(k *repoKept) {
		if k.commits[commit] == nil {
			if len(k.commits) >= keptCommits {
				clear(k.commits)
			}
			k.commits[commit] = &commitKept{folders: map[string][]fileEntry{}}
		}
		do(k.commits[commit])
	})
}

// branchOf is repo's branch name read within branchFor, "" for none.
func (m *memory) branchOf(repo string) (name string) {
	m.with(repo, func(k *repoKept) {
		if time.Since(k.branchAt) < branchFor {
			name = k.branch
		}
	})
	return name
}

func (m *memory) forgetBranch(repo string) {
	m.with(repo, func(k *repoKept) { k.branch = "" })
}

// folder is dir at commit as it was listed, or empty where its parent was
// listed whole and holds nothing of its name.
func (m *memory) folder(repo, commit, dir string) (list []fileEntry, ok bool) {
	m.with(repo, func(k *repoKept) {
		c := k.commits[commit]
		if c == nil {
			return
		}
		if list, ok = c.folders[dir]; ok {
			return
		}
		up, listed := c.folders[path.Dir(dir)]
		if !listed || len(up) >= folderMost {
			return
		}
		for _, e := range up {
			if e.Name == path.Base(dir) {
				return
			}
		}
		ok = true
	})
	return list, ok
}

// tree is commit's tree where it is known.
func (m *memory) tree(repo, commit string) (sha string, ok bool) {
	m.with(repo, func(k *repoKept) {
		if c := k.commits[commit]; c != nil {
			sha = c.tree
		}
	})
	return sha, sha != ""
}

func (m *memory) keepTree(repo, commit, tree string) {
	m.at(repo, commit, func(c *commitKept) { c.tree = tree })
}

// text is the blob sha's text where it was read or written before.
func (m *memory) text(sha string) (string, bool) {
	if m == nil {
		return "", false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.texts[sha]
	return t, ok
}

func (m *memory) keepText(sha, text string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.texts == nil || len(m.texts) >= keptTexts {
		m.texts = map[string]string{}
	}
	m.texts[sha] = text
}
