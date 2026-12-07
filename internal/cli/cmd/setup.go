package cmd

// setup, the machine made ready for the roster:
// skein's plugin written, each agent whose workspace changes layout moved
// and the workspaces a launcher made for agents no longer in the roster
// archived, and every step only a person can take printed as the
// line to type: the clones, an adopted dir's worktree, trust, and loading
// the launchd agent. An agent's own folder is not one:
// the start that needs it makes it. The view's launchd agent is installed,
// and the roster's own watch unit from before the Engine is removed, its
// fleet handed to the Engine, whose unit is installed with it; another
// project's is said, with the line that moves it. Starting the
// Engine at boot with nobody logged in is off, and the step that turns it
// on is said, never taken: no root (R6). It starts no agent, signs nobody
// in (R6), never writes ~/.claude.json or a config home, and never runs
// git or claude to change anything: trust is a person's.

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/adapters/gitread"
	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/config"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/hook"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// skeinPath is the binary the plugin's hooks run: this one, by its full
// path, so a hook never depends on a session's PATH.
var skeinPath = func() string {
	p, err := os.Executable()
	if err != nil {
		return names.Tool
	}
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}

// ensurePlugin writes skein's plugin (the runtime's files for hook.Plugin) where any
// file is missing or differs, through Change, so a dry run says what it
// would write. Only the installed skein writes the machine's plugin; any
// other binary writes its own, and says so: a test build never takes them.
func ensurePlugin(d paths.Dirs) error {
	dir, own, err := startPlugin(d)
	if err != nil {
		return err
	}
	if own {
		con.Info("%s", con.Attn(ownPluginLine(d, dir)))
	}
	files, err := spec.Wired.Runtime("").Plugin.PluginFiles(hook.Plugin(skeinPath()))
	if err != nil {
		return err
	}
	paths := make([]string, 0, len(files))
	for p := range files {
		paths = append(paths, p)
	}
	slices.Sort(paths)
	stale := false
	for _, p := range paths {
		full := filepath.Join(dir, p)
		if have, err := os.ReadFile(full); err == nil && bytes.Equal(have, files[p]) { //nolint:gosec // skein's own plugin
			continue
		}
		stale = true
		con.Change("write %s", ui.Name(full))
	}
	if !stale || con.DryRun() {
		return nil
	}
	return spec.Wired.Runtime("").Plugin.WritePlugin(dir, hook.Plugin(skeinPath()))
}

// personSteps are the trust, adopted folders and add_dirs folders the
// roster needs that are not there: a person's to make. No git
// line is one: a missing clone is made by the first start that needs it,
// and an agent's worktree by its start.
func personSteps(t *config.Tree) ([]string, int) {
	f := t.Formation
	var steps []string
	clones := map[string]string{}
	for _, a := range f.Agents {
		if a.Repo == "" || clones[a.Repo] != "" {
			continue
		}
		main, err := f.CloneDir(t.Dirs(), a.Repo)
		if err != nil {
			return nil, ending.As(ending.Failed, ui.Die("%s's clone: %v", a.Repo, err))
		}
		clones[a.Repo] = main
		if _, err := os.Stat(filepath.Join(main, ".git")); err != nil {
			if _, named := f.Clones[a.Repo]; !named {
				for _, c := range suggestClones(t.Dir(), a.Repo) {
					steps = append(steps, fmt.Sprintf("suggested: your clone %s is %s; to hang its worktrees off it and clone nothing, add to machine.toml's [clones]: %q = %q", c, a.Repo, a.Repo, c))
				}
			}
			steps = append(steps, "trust it once: claude in "+main+", accept the dialog, then /exit")
		}
	}
	dirs, err := missingAddDirs(t)
	if err != nil {
		return nil, ending.As(ending.Failed, ui.Die("%v", err))
	}
	var makes []string
	for _, d := range dirs {
		// A repo's folder is cloned by the start that adds it.
		if d.repo == "" {
			makes = append(makes, "make "+d.path+" (add_dirs of "+strings.Join(d.agents, ", ")+")")
		}
	}
	for _, a := range f.Agents {
		dir, err := f.AgentDir(t.Dirs(), a)
		if err != nil {
			return nil, ending.As(ending.Failed, ui.Die("%s's folder: %v", a.Name, err))
		}
		// skein's own folder is made by the start that needs it; an
		// adopted dir is the person's, and skein makes nothing in its place.
		if _, err := os.Stat(dir); err == nil || a.Repo == "" || a.Dir == "" {
			continue
		}
		steps = append(steps, fmt.Sprintf("%s's dir %s is not there: the roster adopts it, so skein makes nothing; make it, or drop dir and its start makes %s", a.Name, dir, branchOf(a)))
	}
	return append(append(steps, makes...), floorSteps(plan.RosterFloor(t, floorSystem(), writesFloor(t.Dirs())))...), 0
}

// suggestClones are clones of repo setup can see from the fleet folder dir:
// dir itself, or a folder of the repo's name beside it, where its origin is
// repo. They are printed as suggestions only, never written or used until a
// person puts them in machine.toml's [clones] (#143).
func suggestClones(dir, repo string) []string {
	_, name, _ := strings.Cut(repo, "/")
	var out []string
	for _, c := range []string{dir, filepath.Join(filepath.Dir(dir), name)} {
		if slices.Contains(out, c) {
			continue
		}
		if _, err := os.Stat(filepath.Join(c, ".git")); err != nil {
			continue
		}
		if got, err := gitread.Remote(context.Background(), c); err == nil && strings.EqualFold(got, repo) {
			out = append(out, c)
		}
	}
	return out
}

// addDir is a folder an agent's add_dirs names that is not there, and the
// agents that name it.
type addDir struct {
	path   string
	repo   string // owner/name when path is that repo's main clone
	agents []string
}

// missingAddDirs are the add_dirs folders of the roster's agents that are
// not there, each once, in the order the roster first names them. A main
// clone is there once it holds .git, as an agent's repo's is.
func missingAddDirs(t *config.Tree) ([]addDir, error) {
	f := t.Formation
	home, err := f.HomeDir(t.Dirs())
	if err != nil {
		return nil, err
	}
	var out []addDir
	at := map[string]int{} // path to its index in out, or -1 when it is there
	for _, a := range f.Agents {
		e, err := t.Resolve(a.Name)
		if err != nil {
			return nil, err
		}
		for _, d := range e.AddDirs {
			p, err := f.AddDir(t.Dirs(), d)
			if err != nil {
				return nil, fmt.Errorf("%s's add_dirs %s: %w", a.Name, d, err)
			}
			i, seen := at[p]
			if !seen {
				repo := cloneOf(home, p)
				probe := p
				if repo != "" {
					probe = filepath.Join(p, ".git")
				}
				if _, err := os.Stat(probe); err == nil {
					at[p] = -1
					continue
				}
				i, at[p] = len(out), len(out)
				out = append(out, addDir{path: p, repo: repo})
			}
			if i >= 0 && !slices.Contains(out[i].agents, a.Name) {
				out[i].agents = append(out[i].agents, a.Name)
			}
		}
	}
	return out, nil
}

// cloneOf is owner/name when p is <home>/repos/<owner>/<name>, the main
// clone setup makes for a repo, or "".
func cloneOf(home, p string) string {
	rel, err := filepath.Rel(home, p)
	if err != nil {
		return ""
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	if len(parts) != 3 || parts[0] != "repos" || parts[1] == ".." || parts[1] == "." {
		return ""
	}
	return parts[1] + "/" + parts[2]
}

// launchdEnv is a watch's environment, as the up that hands its fleet to
// the Engine finds it, which the Engine gives that fleet's worker: a login
// service sources no shell, so a PATH that reaches skein, tmux, claude and
// every folder on this PATH, HOME, every XDG_ variable, and the launcher's
// and runtime's settings set now, without which a fleet on a private tmux
// sees none of its agents (#206). A profile's AWS_PROFILE stays the shell's.
func launchdEnv(d paths.Dirs) map[string]string {
	env := engine.Env(d.Home, os.Environ(), slices.Concat(spec.EnvSettings, spec.Wired.Runtime("").Env.EnvSettings())...) //nolint:forbidigo // a fleet's worker takes this shell's settings, as its own unit did
	env["PATH"] = launchd().UnitPath(skeinPath(), os.Getenv("PATH"), spec.Wired.Runtime("").Env.Program())                //nolint:forbidigo // as above
	return env
}

// rosterPath is f's file by its full path, as registerFor writes it.
func rosterPath(f *formation.Formation) string {
	abs, _ := filepath.Abs(f.Path())
	if r, err := filepath.EvalSymlinks(abs); err == nil {
		return r
	}
	return abs
}

// SetupOptions are setup's flags.
type SetupOptions struct {
	File string
}

// Setup writes the plugin and says each step only a person can take.
func Setup(o SetupOptions) int {
	d, _ := FoldersOrUnread() // the run's folders, read once here at its start (#3455); unread, the launchers' reads fail by name below
	t, code := loadTree(d, o.File)
	if t == nil {
		return code
	}
	f := t.Formation
	if err := ensurePlugin(d); err != nil {
		return ui.Die("could not write skein's plugin: %v", err)
	}
	if err := registerFor(d, f); err != nil {
		return ui.Die("could not register %s: %v", f.Project, err)
	}
	if _, err := f.HomeDir(d); err != nil {
		return ending.As(ending.Failed, ui.Die("could not tell where %s's home is: %v", f.Project, err))
	}
	steps, code := personSteps(t)
	if code != 0 {
		return code
	}
	ctx := context.Background()
	viewFailed := viewUnit(ctx, d)                            // the view's launchd agent, the plan's first line
	viewFailed += moveUnits(ctx, d, f.Project, rosterPath(f)) // the watch units from before the Engine, and the Engine's own
	unread := 0                                               // reads of the launcher that failed: a move or sweep left undone
	moves, ml, err := movesOf(ctx, d, t)
	if err != nil {
		unread++
		con.Info("%s", con.Attn("which agents change layout could not be read, so none is moved: "+err.Error()))
	}
	for _, m := range moves {
		planMove(m)
	}
	orphans, l, err := orphansOf(ctx, d, t, declaredIn(t))
	if err != nil {
		unread++
		con.Info("%s", con.Attn("the workspaces skein made could not be read, so none is archived: "+err.Error()))
	}
	for _, o := range orphans {
		planOrphan(o)
	}
	for _, s := range steps {
		con.Info("%s %s", con.Attn("you:"), s)
	}
	if con.DryRun() {
		return ui.End(ui.NeedsYou("dry run, nothing written", applyLine(names.Expand(names.Tool+" {setup} --apply"))))
	}
	failed := append(applyMoves(ctx, ml, f.Project, moves), archiveOrphans(ctx, l, f.Project, orphans)...)
	for _, why := range failed {
		con.Info("%s", con.Attn(why))
	}
	if code := unfinished(unread, len(failed)+viewFailed); code != 0 {
		return code
	}
	if len(steps) > 0 {
		return ui.End(ui.NeedsYou(stepsAreYours(len(steps)), strings.TrimPrefix(steps[0], "trust it once: ")))
	}
	return ui.End(ui.Done("the machine is ready: " + names.Expand(names.Tool+" {up} --apply") + " starts the roster"))
}

// unfinished is setup's end when a read of the launcher failed, or a move
// or archive did: the plugin is written, and the rest is not done, so it is
// no success. 0 when there is neither.
func unfinished(unread, failed int) int {
	switch {
	case unread > 0:
		return ending.As(ending.Failed, ui.End(ui.Refused("the plugin is written, and the workspaces skein made could not be read, so nothing was moved or archived: "+names.Expand(names.Tool+" {doctor}")+" says what it could not read")))
	case failed > 0:
		return ending.As(ending.Refused, ui.End(ui.Refused(fmt.Sprintf("the plugin is written, and %s left as it was: each line above says why", plural(failed, "move or archive is", "moves or archives are")))))
	}
	return 0
}

// stepsAreYours is the headline when setup has left n steps for a person.
func stepsAreYours(n int) string {
	return "the plugin is written; " + plural(n, "step is", "steps are") + " yours"
}
