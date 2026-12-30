package gitread

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/fingerprint"
)

// StampOf is the print of the git files that say whether the checkout at dir,
// read as clean and pushed, still is: the folder, HEAD and its log, the
// index, the branch, and that branch on origin. It starts no program. Refs of
// other branches and the config are left out: the worktrees of one clone
// share them, so one agent's fetch would move every other's stamp. A file
// edited and not staged moves none of these.
//
// Taken before the reading it stands for. The zero Print, which has always
// moved, is for a folder that is no checkout's top or whose HEAD or index
// can't be read.
func StampOf(dir string) fingerprint.Print {
	began := time.Now()
	gitDir, common := gitDirs(dir)
	head, index := filepath.Join(gitDir, "HEAD"), filepath.Join(gitDir, "index")
	b, err := os.ReadFile(head) //nolint:gosec // git's own file
	if err != nil {
		return fingerprint.Print{}
	}
	if _, err := os.Stat(index); err != nil {
		return fingerprint.Print{}
	}
	paths := []string{dir, filepath.Join(dir, ".git"), head, filepath.Join(gitDir, "logs", "HEAD"), index}
	if ref, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "ref: "); ok {
		paths = append(paths, filepath.Join(common, filepath.FromSlash(ref)))
		if branch, ok := strings.CutPrefix(ref, "refs/heads/"); ok {
			paths = append(paths, filepath.Join(common, "refs", "remotes", "origin", filepath.FromSlash(branch)))
		}
	}
	return fingerprint.Take(os.Stat, began, paths)
}
