package jobs

import (
	"path/filepath"
	"strings"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// Where is the project and agent whose worktree holds dir, as a job's
// holder names itself when its session left no SKEIN_AGENT: dir is
// <data>/<project>/agents/<agent> or any folder under it, so a run started
// from e2e/ inside the worktree is "skein/e2e", not "pid N". data is d's
// data folder, ${XDG_DATA_HOME:-~/.local/share}/skein. It is a fallback for
// an empty environment only; identity is the environment's.
// ok is false for a folder that is under no agent's worktree, and with no
// data folder known.
func Where(d paths.Dirs, dir string) (project, agent string, ok bool) {
	if d.Data == "" {
		return "", "", false
	}
	root := resolved(d.Data)
	rel, err := filepath.Rel(root, resolved(dir))
	if err != nil {
		return "", "", false
	}
	parts := strings.Split(rel, string(filepath.Separator))
	if len(parts) < 3 || parts[1] != "agents" || parts[0] == ".." || parts[0] == "" || parts[2] == "" {
		return "", "", false
	}
	return parts[0], parts[2], true
}

// resolved is p with its links followed where it exists, else cleaned.
func resolved(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return filepath.Clean(p)
}

// Identity is who runs skein job: SKEIN_PROJECT, SKEIN_AGENT and SKEIN_KIND
// from the environment, and with no SKEIN_AGENT the agent whose worktree
// getwd is in, under d's data folder, when it is in one.
func Identity(d paths.Dirs, get func(string) string, getwd func() (string, error)) (project, agent, kind string) {
	project, agent, kind = get("SKEIN_PROJECT"), get("SKEIN_AGENT"), get("SKEIN_KIND")
	if agent == "" {
		if cwd, err := getwd(); err == nil {
			if p, a, ok := Where(d, cwd); ok {
				project, agent = p, a
			}
		}
	}
	return project, agent, kind
}
