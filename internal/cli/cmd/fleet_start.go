package cmd

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/birdtable/go-files/write"

	"github.com/birdtable/skein/internal/accounts"
	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/config"
	"github.com/birdtable/skein/internal/domain/brief"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/hook"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/standdown"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
	"github.com/birdtable/skein/internal/talk"
)

// wake is the notes held for agent, as its first prompt: its FileChanged
// hook fires only for a note written after the session started.
// They are marked taken once its launch is recorded, and mark is the
// inbox line they run to, which its bind delivers only what came after.
func (fl *crew) wake(project, agent string) (wake string, mark int) {
	notes, mark, err := inbox.Held(fl.Dirs, project, agent)
	if err != nil || len(notes) == 0 || talk.Withholds(fl.Dirs, project, agent, notes, fleetNow()) {
		return "", 0
	}
	for _, n := range notes {
		if n.Hold != "" && !con.DryRun() {
			_ = ledger.Append(fl.Dirs, ledger.ReleasedLine(fleetNow(), project, agent, n.ID, fleetNow().Sub(n.At))) //nolint:errcheck // the note is delivered either way
		}
	}
	if fl.Taken == nil {
		fl.Taken = map[string]int{}
	}
	fl.Taken[agent] = mark
	return strings.TrimSpace(inbox.Wake(notes)), mark
}

// folderThere is whether agent's folder is where a start needs it: a remote
// launcher makes its own on its own machine, so none is read here.
func (fl *crew) folderThere(dir, agent string) bool {
	st, err := os.Stat(dir)
	return lifecycle.Remote(fl.Launcher, agent) || (err == nil && st.IsDir())
}

// startDir is the folder a starts in: its own, and for an instance one of
// its own too (#3584).
func (fl *crew) startDir(a plan.Agent) (string, error) {
	if a.Instance {
		return lifecycle.ThrowawayDir(fl.Dirs, fl.Roster.Project, fl.Roster.Home, a.Name, a.Kind, a.Effective.Limits.Worktree)
	}
	ag, _ := fl.Roster.Agent(a.Name)
	return fl.Roster.AgentDir(fl.Dirs, ag)
}

// spec writes a's settings and MCP files and returns its start's spec: the
// launch line, from config.Effective alone.
func (fl *crew) spec(a plan.Agent, prompt string) (spec.StartSpec, error) {
	f, e := fl.Roster, a.Effective
	dir, err := fl.startDir(a)
	if err != nil {
		return spec.StartSpec{}, err
	}
	scratch, tmp, err := lifecycle.AgentFolders(fl.Dirs, f.Project, a.Name, os.MkdirAll, dir, a.Instance)
	if err != nil {
		return spec.StartSpec{}, err
	}
	if !fl.folderThere(dir, a.Name) {
		return spec.StartSpec{}, fmt.Errorf("its folder %s is not there: %s prints the line that makes it", dir, "skein setup")
	}
	sd, err := agentState(fl.Dirs, f.Project, a.Name)
	if err != nil {
		return spec.StartSpec{}, err
	}
	// skein starts only an agent that is not running, so a stand-down
	// request still here was asked of a run that ended. A resume keeps the
	// session id the request names, and its Stop hook told the new run to
	// stand down.
	if err := standdown.Clear(fl.Dirs, f.Project, a.Name); err != nil {
		return spec.StartSpec{}, fmt.Errorf("clearing the stand-down asked of its last run: %w", err)
	}
	if err := os.MkdirAll(sd, 0o700); err != nil {
		return spec.StartSpec{}, err
	}
	startID, err := newID()
	if err != nil {
		return spec.StartSpec{}, err
	}
	// the fleet's own env first: skein's names are reserved, so none is lost
	env := map[string]string{}
	maps.Copy(env, e.Env)
	maps.Copy(env, map[string]string{"SKEIN_PROJECT": f.Project, "SKEIN_AGENT": a.Name, "SKEIN_KIND": a.Kind,
		"SKEIN_START_ID": startID, config.EnvVar: e.Hash, hook.EnvContract: strconv.Itoa(brief.Contract), "CLAUDE_CODE_SESSIONEND_HOOKS_TIMEOUT_MS": "5000"})
	if e.SubagentModel != "" {
		env["CLAUDE_CODE_SUBAGENT_MODEL"] = e.SubagentModel
	}
	addDirs, err := f.AddDirs(fl.Dirs, e.AddDirs)
	if err != nil {
		return spec.StartSpec{}, err
	}
	addDirs = append(addDirs, scratch)
	s := spec.StartSpec{Project: f.Project, Agent: a.Name, Kind: a.Kind, StartID: startID, Dir: dir, Name: a.Name,
		Model: e.Model, Effort: e.Effort, Context: e.Context, RemoteControl: e.RemoteControl, Chrome: e.Chrome, Mode: e.Mode,
		AddDirs: addDirs, Tmp: tmp, Plugins: e.Plugins, Settings: filepath.Join(sd, "settings.json"), Prompt: prompt}
	if s.Prompt == "" {
		s.Prompt = e.StartPrompt
	}
	s.Wake, s.WakeMark = fl.wake(f.Project, a.Name)
	if pd, _, err := startPlugin(fl.Dirs); err == nil {
		if _, err := os.Stat(filepath.Join(pd, ".claude-plugin", "plugin.json")); err != nil {
			return spec.StartSpec{}, fmt.Errorf("skein's plugin is not at %s: skein setup --apply writes it", pd)
		}
		s.PluginDir = pd
	}
	if e.MCP != nil {
		defs, err := fl.mcpDefs()
		if err != nil {
			return spec.StartSpec{}, err
		}
		b, err := spec.Wired.Runtime(e.Runtime).MCP.MCPFile(e.MCP, defs)
		if err != nil {
			return spec.StartSpec{}, err
		}
		s.MCPConfig, s.MCPBeside = filepath.Join(sd, "mcp.json"), !e.Strict()
		if err := write.File(s.MCPConfig, b, write.Mode(0o600)); err != nil {
			return spec.StartSpec{}, err
		}
	}
	acct, err := fl.found.Account(a.Pin())
	if err != nil {
		return spec.StartSpec{}, fmt.Errorf("which config home it runs in: %w", err)
	}
	s.Home, s.Account, s.AccountBy = acct.Home, acct.Label, bound.AccountByRoster
	if a.AccountBy == bound.AccountByCommand {
		s.AccountBy = bound.AccountByCommand
	}
	home, isDefault, _ := accounts.DirOf(acct, fl.found.Homes)
	if !isDefault {
		s.ConfigDir = home
	}
	unread, err := lifecycle.WriteSettings(spec.Wired.Runtime(e.Runtime).Settings, spec.SettingsSpec{Allow: e.Allow, Deny: e.Deny, Env: env, RemoteControl: e.RemoteControl, StrictMCP: e.Strict(), Inbound: e.Inbound, PluginsEnabled: e.PluginsEnabled, ClaudeAISkills: e.ClaudeAISkills, Home: home, Dir: dir}, s.Settings)
	if err != nil {
		return spec.StartSpec{}, err
	}
	if unread != nil { // plugins_enabled read past a plugin list it could not read (G-528)
		ui.Warn("%s: %v", a.Name, unread)
	}
	return s, nil
}
