package cmd

// Setup is skein fleet init in a folder that has a skein.toml: the machine's
// steps (machinesteps.go), then each agent whose workspace changes layout
// moved and the workspaces a launcher made for agents no longer in the roster
// archived, and every step only a person can take printed as the line to
// type (foldersteps.go). An agent's own folder is not one: the start that
// needs it makes it. Each fleet's watch unit from before the Engine is moved
// to it. The login service is skein engine enable's, and starting the Engine
// at boot is said, never taken: no root (R6). It starts no agent, signs
// nobody in (R6), and never runs git or claude to change anything.

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/app/httphook"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/hook"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/programs"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// SetSkein names the skein program by its full path, for a program that is
// not it and runs its commands: skein-engine, whose loops start agents. It is
// called as the program is wired, before any command runs.
func SetSkein(path string) { skeinPath = func() string { return resolved(path) } }

// skeinPath is the binary the plugin's hooks run: this one, or the one
// SetSkein named, by its full path, so a hook never depends on a session's
// PATH.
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

// typedSkein is this skein by the path it is typed by (programs.Typed), for
// what is written down and read after an update: the hooks, and the PATH of
// what the Engine runs.
func typedSkein() string { return programs.Typed(skeinPath(), programs.Skein()) }

// hookPlugin is the plugin the running skein writes: its entries run the
// small hook program of its release, and skein itself where that one is not
// beside it, as after a go install of skein alone, which doctor says.
func hookPlugin() spec.PluginSpec {
	s := hook.Plugin(typedSkein())
	s.Small = programs.HookOf(skeinPath(), Runnable)
	return s
}

// ensurePlugin writes skein's plugin (the runtime's files for hookPlugin) where any
// file is missing or differs, through Change, so a dry run says what it
// would write. Only the installed skein writes the machine's plugin; any
// other binary writes its own, and says so: a test build never takes them.
// Where machine.toml names a port for the http hook, the plugin that asks
// there is written beside it.
func ensurePlugin(d paths.Dirs) error {
	dir, own, err := startPlugin(d)
	if err != nil {
		return err
	}
	if own {
		con.Info("%s", con.Attn(ownPluginLine(d, dir)))
	}
	if err := writePlugin(dir, hookPlugin()); err != nil {
		return err
	}
	if port := httpHookPort(d); port != 0 {
		return writePlugin(httphook.Folder(dir), httphook.Plugin(hookPlugin(), port))
	}
	return nil
}

// writePlugin writes the plugin s is at dir where any of its files is
// missing or differs, each said through Change.
func writePlugin(dir string, s spec.PluginSpec) error {
	files, err := spec.Wired.Runtime("").Plugin.PluginFiles(s)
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
	return spec.Wired.Runtime("").Plugin.WritePlugin(dir, s)
}

// launchdEnv is a watch's environment, as the up that hands its fleet to
// the Engine finds it, which the Engine gives that fleet's worker: a login
// service sources no shell, so a PATH that reaches skein, tmux, claude and
// every folder on this PATH, the home, the variables that move skein's
// folders (engine.Env), and the launcher's
// and runtime's settings set now, without which a fleet on a private tmux
// sees none of its agents. A profile's AWS_PROFILE stays the shell's.
func launchdEnv(d paths.Dirs) map[string]string {
	env := engine.Env(d.Home, os.Environ(), carriedVars()...)                                               //nolint:forbidigo // a fleet's worker takes this shell's settings, as its own unit did
	env["PATH"] = launchd().UnitPath(typedSkein(), os.Getenv("PATH"), spec.Wired.Runtime("").Env.Program()) //nolint:forbidigo // as above
	return env
}

// carriedVars is the launcher's and the runtime's settings, which a worker is
// handed beside PATH, the home and the folders' variables (launchdEnv).
func carriedVars() []string {
	return slices.Concat(spec.EnvSettings, spec.Wired.Runtime("").Env.EnvSettings())
}

// rosterPath is f's file by its full path, as registerFor writes it.
func rosterPath(f *roster.Formation) string {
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

// Setup is fleet init in a folder with a roster: the machine made ready for
// it, the launcher's workspaces moved, and each step only a person can take
// said. It never writes the roster.
func Setup(ctx context.Context, o SetupOptions) int {
	// the run's folders, read once here at its start; unread, the launchers' reads fail by name below
	d, _ := FoldersOrUnread()      //nolint:contextcheck // the registry bounds its own wait on the Engine
	t, code := loadTree(d, o.File) //nolint:contextcheck // the registry bounds its own wait on the Engine
	if t == nil {
		return code
	}
	f := t.Formation
	steps, code := readied(ctx, d, t)
	if code != 0 {
		return code
	}
	viewFailed := moveUnits(ctx, d, f.Project) // the Engine's unit, moved to its program where it runs another
	unread := 0                                // reads of the launcher that failed: a move or sweep left undone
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
	sayYours(steps)
	if con.DryRun() {
		return dryRan("nothing written")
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
	return ui.End(ui.Done("the machine is ready: " + names.Expand(names.Tool+" {up}") + " starts the roster"))
}

// readied is the machine made ready for t's fleet (readyMachine) and every
// step left for a person, or the code of a failure it said.
func readied(ctx context.Context, d paths.Dirs, t *roster.Tree) ([]string, int) {
	floor, err := readyMachine(d, t) //nolint:contextcheck // the registry bounds its own wait on the Engine
	if err != nil {
		return nil, ui.Die("%v", err)
	}
	if _, err := t.Formation.HomeDir(d); err != nil {
		return nil, ending.As(ending.Failed, ui.Die("could not tell where %s's home is: %v", t.Formation.Project, err))
	}
	steps, code := personSteps(ctx, t)
	return append(steps, floor...), code
}

// sayYours prints steps, each a person's.
func sayYours(steps []string) {
	for _, s := range steps {
		con.Info("%s %s", con.Attn("you:"), s)
	}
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
