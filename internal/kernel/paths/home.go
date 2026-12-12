package paths

import (
	"errors"
	"path/filepath"
	"strings"
)

// Dirs is skein's folders, read once by internal/adapters/dirs and passed down, its methods
// reading no process: the home, for ~, and skein's own, Run "" where there is none.
// RealHome is the home by its real path where it sits behind a link, as /tmp is /private/tmp
// on a Mac, resolved where Dirs is read, since the kernel reads no file; "" where it
// could not be resolved, and Tilde then reads the home as written alone.
type Dirs struct {
	Home, RealHome                  string
	Config, State, Cache, Run, Data string
}

var errNoHome = errors.New("the person's home folder is not known")

// Agent is project's agent's folder in skein's state: <state>/<project>/agents/<agent>.
func (d Dirs) Agent(project, agent string) (string, error) {
	return AgentIn(d.State, project, agent)
}

// Scratch is project's agent's scratch folder, in its folder, where git
// never sees it; Tmp is its TMPDIR beside it, pruned with it.
func (d Dirs) Scratch(project, agent string) (string, error) {
	return d.beside(project, agent, "scratch")
}

// Shims is project's agent's folder of shims, beside its scratch: the
// programs a session start puts first on the session's PATH.
func (d Dirs) Shims(project, agent string) (string, error) { return d.beside(project, agent, "bin") }

// Tmp is project's agent's TMPDIR, beside its scratch.
func (d Dirs) Tmp(project, agent string) (string, error) { return d.beside(project, agent, "tmp") }

// Caches is project's agent's folder for its tools' caches, beside its
// scratch: a session's SKEIN_CACHE_DIR, which no install and no rebuild of
// a worktree clears, where a repo keeps a linter's or a compiler's cache.
func (d Dirs) Caches(project, agent string) (string, error) { return d.beside(project, agent, "cache") }

func (d Dirs) beside(project, agent, name string) (string, error) {
	p, err := d.Agent(project, agent)
	if err != nil {
		return "", err
	}
	return filepath.Join(p, name), nil
}

// ProjectHome is a project's home with ~ expanded: configured, the roster's
// home, when it sets one, or <data>/<project>, so a roster moves.
func (d Dirs) ProjectHome(project, configured string) (string, error) {
	if configured != "" {
		return d.Expand(configured)
	}
	if d.Data == "" {
		return "", errNoHome
	}
	return filepath.Join(d.Data, project), nil
}

// AgentDir is where the agent name works: dir, the folder it adopts, when
// it has one, or <home>/agents/<name>, home as ProjectHome has it.
func (d Dirs) AgentDir(project, configured, name, dir string) (string, error) {
	if dir != "" {
		return d.Expand(dir)
	}
	home, err := d.ProjectHome(project, configured)
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "agents", name), nil
}

// AddDir is where an add_dirs entry points: ~ and ~/ the person's home, an
// absolute path itself, a relative one under the project's home.
func (d Dirs) AddDir(project, configured, entry string) (string, error) {
	if entry == "~" || strings.HasPrefix(entry, "~/") || filepath.IsAbs(entry) {
		return d.Expand(entry)
	}
	home, err := d.ProjectHome(project, configured)
	if err != nil {
		return "", err
	}
	return filepath.Join(home, entry), nil
}

// Expand is path with a leading ~ or ~/ made the person's home, cleaned.
// Any other path is only cleaned: ~alex/ is not read as alex's home.
func (d Dirs) Expand(path string) (string, error) {
	if path != "~" && !strings.HasPrefix(path, "~/") {
		return filepath.Clean(path), nil
	}
	if d.Home == "" {
		return "", errNoHome
	}
	return filepath.Join(d.Home, strings.TrimPrefix(strings.TrimPrefix(path, "~"), "/")), nil
}

// Tilde is path as skein.toml holds it, Expand's inverse: ~/... under the person's home, ~ the
// home itself. The home is both its forms, as written and RealHome, and path is as
// written and by its real path where all of it exists.
func (d Dirs) Tilde(path string) string {
	path = filepath.Clean(path)
	if d.Home == "" {
		return path
	}
	homes := []string{filepath.Clean(d.Home)}
	if d.RealHome != "" {
		homes = append(homes, filepath.Clean(d.RealHome))
	}
	for _, h := range homes {
		for _, p := range append([]string{path}, evaluated(path)...) {
			if rel, err := filepath.Rel(h, p); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				if rel == "." {
					return "~"
				}
				return "~/" + filepath.ToSlash(rel)
			}
		}
	}
	return path
}

// evaluated is p by its real path where all of it can be read, else nothing:
// Tilde then compares it as written alone, never a guess.
func evaluated(p string) []string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return []string{r}
	}
	return nil
}
