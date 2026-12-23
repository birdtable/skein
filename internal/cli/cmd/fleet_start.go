package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"github.com/birdtable/go-files/write"

	"github.com/birdtable/skein/internal/adapters/account"
	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/app/httphook"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/app/standdowns"
	"github.com/birdtable/skein/internal/domain/brief"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/hook"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/step"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// folderThere is whether agent's folder is where a start needs it: a remote
// launcher makes its own on its own machine, so none is read here.
func (fl *crew) folderThere(dir, agent string) bool {
	st, err := os.Stat(dir)
	return lifecycle.Remote(fl.Launcher, agent) || (err == nil && st.IsDir())
}

// startDir is the folder a starts in: its own, and for an instance one of
// its own too.
func (fl *crew) startDir(a plan.Agent) (string, error) {
	if a.Instance {
		return lifecycle.ThrowawayDir(fl.Dirs, fl.Roster.Project, fl.Roster.Home, a.Name, a.Kind, a.Effective.Limits.Worktree)
	}
	ag, _ := fl.Roster.Agent(a.Name)
	return fl.Roster.AgentDir(fl.Dirs, ag)
}

// starting is loop.Starter on this machine.
type starting struct{ fl *crew }

func (st starting) Ready(ctx context.Context, a plan.Agent) (loop.Folders, error) {
	fl, project := st.fl, st.fl.Roster.Project
	dir, err := fl.startDir(a)
	if err != nil {
		return loop.Folders{}, err
	}
	scratch, tmp, cache, err := lifecycle.AgentFolders(fl.Dirs, project, a.Name, os.MkdirAll, dir, a.Instance)
	if err != nil {
		return loop.Folders{}, err
	}
	if !fl.folderThere(dir, a.Name) {
		return loop.Folders{}, fmt.Errorf("its folder %s is not there: %s prints the line that makes it", dir, "skein fleet init")
	}
	sd, err := agentState(fl.Dirs, project, a.Name)
	if err != nil {
		return loop.Folders{}, err
	}
	// skein starts only an agent that is not running, so a stand-down
	// request still here was asked of a run that ended. A resume keeps the
	// session id the request names, and its Stop hook told the new run to
	// stand down.
	if err := standdowns.Clear(ctx, fl.Dirs, project, a.Name); err != nil {
		return loop.Folders{}, fmt.Errorf("clearing the stand-down asked of its last run: %w", err)
	}
	return loop.Folders{Dir: dir, Scratch: scratch, Tmp: tmp, Cache: cache, State: sd}, os.MkdirAll(sd, 0o700)
}

func (st starting) NewID() (string, error) { return newID() }

func (st starting) Env(subagentModel string) map[string]string {
	env := map[string]string{hook.EnvContract: strconv.Itoa(brief.Contract), "CLAUDE_CODE_SESSIONEND_HOOKS_TIMEOUT_MS": "5000"}
	if subagentModel != "" {
		env["CLAUDE_CODE_SUBAGENT_MODEL"] = subagentModel
	}
	return env
}

func (st starting) Plugin(ctx context.Context, a plan.Agent, c spec.HookCaller, home, dir string) (string, map[string]string, error) {
	pd, _, err := startPlugin(st.fl.Dirs)
	if err != nil {
		return "", nil, nil //nolint:nilerr // no folder for a plugin is a start without one
	}
	if _, err := os.Stat(filepath.Join(pd, ".claude-plugin", "plugin.json")); err != nil {
		return "", nil, fmt.Errorf("skein's plugin is not at %s: skein fleet init --apply writes it", pd)
	}
	c.LaunchContract = strconv.Itoa(brief.Contract)
	folder, env, err := httphook.Session(httphook.Start{Port: httpHookPort(st.fl.Dirs), State: st.fl.Dirs.State, Engine: startsEngine(ctx, st.fl.Dirs), Caller: c,
		Remote: lifecycle.Remote(st.fl.Launcher, a.Name), Home: home, Dir: dir, System: floorSystem(),
		Plugin: pd, Spec: hook.Plugin(skeinPath()), Writer: spec.Wired.Runtime(a.Effective.Runtime).Plugin, Version: runtimeVersion(ctx, a.Effective.Runtime)})
	switch {
	case err == nil:
		return folder, env, nil
	case !errors.Is(err, httphook.ErrOff):
		st.fl.warn("%s asks the Engine by the hook program, not over http: %v", a.Name, err)
	}
	return pd, nil, nil
}

func (st starting) MCP(ctx context.Context, a plan.Agent, state string) (string, error) {
	e := a.Effective
	if e.MCP == nil {
		return "", nil
	}
	defs, err := st.fl.mcpDefs()
	if err != nil {
		return "", err
	}
	b, err := spec.Wired.Runtime(e.Runtime).MCP.MCPFile(e.MCP, defs)
	if err != nil {
		return "", err
	}
	path := filepath.Join(state, "mcp.json")
	return path, step.Act(ctx, func(context.Context) error { return write.File(path, b, write.Mode(0o600)) })
}

func (st starting) Licence(a plan.Agent) (loop.Licence, error) {
	acct, err := st.fl.found.Account(a.Pin())
	if err != nil {
		return loop.Licence{}, err
	}
	l := loop.Licence{Account: acct, By: bound.AccountByRoster}
	if a.AccountBy == bound.AccountByCommand {
		l.By = bound.AccountByCommand
	}
	l.Dir, l.Default, _ = account.DirOf(acct, st.fl.found.Homes)
	return l, nil
}

func (st starting) Settings(ctx context.Context, a plan.Agent, s spec.SettingsSpec, path string) error {
	var unread error
	err := step.Act(ctx, func(context.Context) (err error) {
		unread, err = lifecycle.WriteSettings(spec.Wired.Runtime(a.Effective.Runtime).Settings, s, path)
		return err
	})
	if err == nil && unread != nil { // plugins_enabled read past a plugin list it could not read
		ui.Warn("%s: %v", a.Name, unread)
	}
	return err
}
