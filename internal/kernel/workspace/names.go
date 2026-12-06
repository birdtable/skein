package workspace

import "path/filepath"

// BranchOf is the branch an agent's folder is made on and its pull requests
// are pushed from: skein/<agent>, or worktree where the roster names another.
func BranchOf(agent, worktree string) string {
	if worktree != "" && worktree != agent {
		return worktree
	}
	return "skein/" + agent
}

// FolderOf is where an agent's folder is made under agents, the project's
// agents folder: <agents>/<agent> (G-606).
func FolderOf(agents, agent string) string { return filepath.Join(agents, agent) }

// Resolve is w with the folder and branch its request leaves out filled by
// the one rule every launcher shares: so tmux and Superset, given
// one request, answer one folder and one branch. A Dir or Branch the request
// names is kept, and agents is the project's agents folder.
func Resolve(w Workspace, agents string) Workspace {
	if w.Dir == "" && agents != "" {
		w.Dir = FolderOf(agents, w.Agent)
	}
	if w.Branch == "" {
		w.Branch = BranchOf(w.Agent, "")
	}
	return w
}
