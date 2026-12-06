package git

import (
	"os"
	"path/filepath"
	"strings"
)

// added says whether dir is already a worktree of main on branch: the second
// add of the same agent's folder changes nothing (G-315, #2395). It reads two
// small files git itself wrote, never runs git: dir/.git, a file naming the
// worktree's own folder under main's .git/worktrees, and that folder's HEAD,
// which names the branch checked out. A folder that is there and is anything
// else, another clone, another branch, files of an agent's own, is not added,
// and git's refusal of it stands.
func added(main, dir, branch string) bool {
	link, err := os.ReadFile(filepath.Join(dir, ".git")) //nolint:gosec // the agent's folder, named by the caller
	if err != nil {
		return false
	}
	gitdir, ok := strings.CutPrefix(strings.TrimSpace(string(link)), "gitdir: ")
	if !ok {
		return false
	}
	if !filepath.IsAbs(gitdir) {
		gitdir = filepath.Join(dir, gitdir)
	}
	own, err := filepath.EvalSymlinks(filepath.Dir(gitdir))
	if err != nil {
		return false
	}
	want, err := filepath.EvalSymlinks(filepath.Join(main, ".git", "worktrees"))
	if err != nil || own != want {
		return false
	}
	head, err := os.ReadFile(filepath.Join(gitdir, "HEAD")) //nolint:gosec // read from the folder .git names
	if err != nil {
		return false
	}
	return strings.TrimSpace(string(head)) == "ref: refs/heads/"+branch
}
