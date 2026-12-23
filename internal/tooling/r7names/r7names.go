// Package r7names writes the private-names check's list of forbidden names, the one hatch names
// reads: the floor of digests this package holds, and a real
// roster's names, a skein.toml kept outside the repo. The list is kept
// outside the tree too, since hatch refuses a list a commit could change.
//
// A line is hatch's: the SHA-256 of a name folded to lower case, a letter
// count when the name is one unbroken word (so it is found glued inside a
// longer one), and a what, which a finding's exception names. The digests
// hide nothing: a short name's SHA-256 is reversed from a list of names in
// moments, and the design documents name the first user in plain text on
// purpose. The floor is spelling-avoidance, a catch for the common slip; the
// roster is the real list.
package r7names

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/facts/roster/read"
)

// floor is the digests of the first owner's words: a login, a family name,
// a server, sibling tools and the first user's project.
func floor() []struct{ sha, what string } {
	return []struct{ sha, what string }{
		{"d7ae9de750a5640adf6e724d72643767faa73bca2941781dae9d276ff2d4b4ca", OwnersName},
		{"c559ae29451b3bb4fea648f03d701bf4b0952651acb19b9ce3f6b14d03233532", PrivateWord},
		{"32ded712566e352ec62d7c802a3d6339c7d4950950601cac3bf7947a8929ca73", PrivateWord},
		{"e43b64ac515180de14b5e7078a9458c9ff61907aeb80c3e5d8459fca4a077ac4", PrivateWord},
		{"d7cce549748ffa468fbbb6fba1f5dba38d162abd0480256925c1f40e22c2ec4c", PrivateWord},
		{"23c03436f216d0e3f823deb87278b50ae905bcc2ca8d6df3b1e935fdc3900f95", PrivateWord},
		{"4ee8f1fd18b7a99f85c282adce171d250338696f36c79cc054a5bd0cbf153030", OwnersName},
		{"f5883408b1e668395f4f7dc03d877f648689f72c887b0827273df264a525af91", PrivateWord},
	}
}

// floorLengths is the lengths of the words behind floor. Each digest is
// written once at each, since the list says no word's own: a count that is
// not its word's finds nothing.
func floorLengths() []int { return []int{4, 5, 6, 7, 9, 10} }

// The whats of the list's rows, which names-exceptions names.
const (
	OwnersName  = "the owner's name"
	PrivateWord = "a private word"
	RosterName  = "a name from the roster"
	RosterRepo  = "a repo from the roster"
)

// reposFolder is a folder that holds repos, and a roster's key for a list of them.
const reposFolder = "repos"

// commonWords is the roster words too common to be private: a role, a team,
// a kind. A roster's names drop them, and every name under four letters.
func commonWords() []string {
	return []string{"acme", "agent", "builder", "fleet", "hub", "lead", "main", "notes", "reviewer", "scout", "shop", "skein", "team", "tidy", "web",
		// the integrations, which the engine names on purpose
		"claude", "codex", "tmux", "superset", "orca",
		// the places a folder named in a roster is under
		"worktrees", reposFolder, "docs", "runs", "agents", "home", "users", "git-repositories", "gitrepositories"}
}

// Name is one name of a roster: its words, folded to lower case, and whether
// it is a repo's.
type Name struct {
	Words []string
	Repo  bool
}

// Joined is the name's words run together.
func (n Name) Joined() string { return strings.Join(n.Words, "") }

// Floor is the floor's list lines.
func Floor() []string {
	var out []string
	for _, w := range floor() {
		for _, n := range floorLengths() {
			out = append(out, fmt.Sprintf("%s %d %s", w.sha, n, w.what))
		}
	}
	return out
}

// Lines is each name's list lines. Every name is found run together, glued
// inside a longer word too. A name of more than one word is found as its
// words, whatever separates them, and a repo's only as written with hyphens:
// "Sales Service" in prose is ordinary words, not the repo.
func Lines(names []Name) []string {
	var out []string
	for _, n := range names {
		what := RosterName
		if n.Repo {
			what = RosterRepo
		}
		j := n.Joined()
		out = append(out, fmt.Sprintf("%s %d %s", digest(j), len(j), what))
		if len(n.Words) < 2 {
			continue
		}
		sep := " "
		if n.Repo {
			sep = "-"
		}
		out = append(out, fmt.Sprintf("%s 0 %s", digest(strings.Join(n.Words, sep)), what))
	}
	return out
}

func digest(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// Read is the names a roster holds: its project, every repo's owner and the
// [r7] words for its people, split at any separator; and the repos it names
// anywhere (a `repo` or `repos` in any table, and the repo folder a `dir` or
// `add_dirs` names under worktrees/ or git-repositories/), split at a
// hyphen, an underscore or a dot. own, the words of the repo this engine is
// built in, which a roster may name too, is left out, as are commonWords and
// names under four letters. Read with no schema, since [r7] is no key of
// skein.toml's own, and walked whole, since a repo named in a table the
// guard did not know passed.
func Read(path string, own []string) ([]Name, error) {
	src, err := os.ReadFile(path) //nolint:gosec // the roster its caller names, read only
	if err != nil {
		return nil, fmt.Errorf("the roster %s could not be read: %w", path, err)
	}
	r, err := read.Tree(path, src)
	if err != nil {
		return nil, fmt.Errorf("the roster could not be read: %w", err)
	}
	var raw, rawRepos []string
	for _, key := range []string{"fleet", "project"} { // project until 0.6
		if name, ok := r[key].(string); ok {
			raw = append(raw, name)
		}
	}
	if r7, ok := r["r7"].(map[string]any); ok {
		raw = append(raw, stringsOf(r7["words"])...)
	}
	rosterNames(r, func(key, v string) {
		if key == "repo" {
			owner, name, _ := strings.Cut(v, "/")
			raw = append(raw, owner)
			rawRepos = append(rawRepos, name)
			return
		}
		rawRepos = append(rawRepos, repoFolders(v)...)
	})
	var out []Name
	keep := func(l []string, repo bool) {
		for _, s := range l {
			n := Name{Words: split(s, repo), Repo: repo}
			j := n.Joined()
			if len(j) >= 4 && !slices.Contains(commonWords(), j) && !slices.Contains(own, j) &&
				!slices.ContainsFunc(out, func(o Name) bool { return o.Joined() == j && o.Repo == repo }) {
				out = append(out, n)
			}
		}
	}
	keep(raw, false)
	keep(rawRepos, true)
	return out, nil
}

// split is s's words in lower case: runs of A-Z, a-z and 0-9, cut where the
// case turns from lower to upper. A repo's name is cut only at a hyphen, an
// underscore or a dot, and where its case turns.
func split(s string, repo bool) []string {
	var out []string
	var cur []byte
	flush := func() {
		if len(cur) > 0 {
			out = append(out, strings.ToLower(string(cur)))
			cur = nil
		}
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		alnum := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
		if !alnum {
			if !repo || c == '-' || c == '_' || c == '.' {
				flush()
			}
			continue
		}
		if c >= 'A' && c <= 'Z' && len(cur) > 0 && (cur[len(cur)-1] >= 'a' && cur[len(cur)-1] <= 'z' || cur[len(cur)-1] >= '0' && cur[len(cur)-1] <= '9') {
			flush()
		}
		cur = append(cur, c)
	}
	flush()
	return out
}

// rosterNames calls fn for every string a table holds under a key that names a
// repo or a folder, at any depth.
func rosterNames(v any, fn func(key, s string)) {
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			if k == "r7" {
				continue
			}
			if slices.Contains([]string{"repo", reposFolder, "dir", "dirs", "add_dirs"}, k) {
				for _, s := range stringsOf(e) {
					fn(strings.TrimSuffix(k, "s"), s)
				}
				continue
			}
			rosterNames(e, fn)
		}
	case []map[string]any:
		for _, e := range x {
			rosterNames(e, fn)
		}
	case []any:
		for _, e := range x {
			rosterNames(e, fn)
		}
	}
}

func stringsOf(v any) []string {
	switch x := v.(type) {
	case string:
		return []string{x}
	case []any:
		var l []string
		for _, e := range x {
			if s, ok := e.(string); ok {
				l = append(l, s)
			}
		}
		return l
	case []string:
		return x
	}
	return nil
}

// repoFolders are the repo folders in a path: the one under worktrees/, and
// the owner's and repo's under git-repositories/ or repos/, never the
// worktree folder under the repo, which is an agent's or a branch's name.
func repoFolders(p string) []string {
	segs := strings.Split(p, "/")
	var l []string
	for i, seg := range segs {
		switch seg {
		case "worktrees":
			if i+1 < len(segs) {
				l = append(l, segs[i+1])
			}
		case "git-repositories", reposFolder:
			if i+2 < len(segs) {
				l = append(l, segs[i+2])
			}
		}
	}
	return l
}

// OwnModule is the words of the module path in the go.mod at path: the repo
// the engine is built in, whose name every import line holds.
func OwnModule(path string) []string {
	b, err := os.ReadFile(path) //nolint:gosec // the go.mod its caller names, read only
	if err != nil {
		return nil
	}
	var l []string
	for f := range strings.FieldsSeq(strings.SplitN(string(b), "\n", 2)[0]) {
		for seg := range strings.SplitSeq(f, "/") {
			l = append(l, strings.Join(split(seg, false), ""))
		}
	}
	return l
}

// Write writes the list to out, an absolute path outside the tree, readable
// by its owner alone as hatch asks: the floor, and when roster is not "" its
// names. A roster that cannot be read, or holds no name long enough to
// check, fails: a guard that cannot read its list refuses.
func Write(out, roster string, own []string) error {
	lines := Floor()
	if roster != "" {
		names, err := Read(roster, own)
		if err != nil {
			return err
		}
		if len(names) == 0 {
			return fmt.Errorf("the roster %s holds no name long enough to check", roster)
		}
		lines = append(lines, Lines(names)...)
	}
	return os.WriteFile(out, []byte(strings.Join(lines, "\n")+"\n"), 0o600)
}
