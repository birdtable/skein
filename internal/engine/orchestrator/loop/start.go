package loop

// One start's spec, and what the plan says of the licence it runs on.
// Nothing here reads or writes the machine: Starter does.

import (
	"context"
	"fmt"
	"maps"
	"path/filepath"
	"strconv"

	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// Folders are where one start runs: its own folder, its scratch and temp
// folders, and its folder of skein's state.
type Folders struct{ Dir, Scratch, Tmp, Cache, State string }

// A Licence is the account a start runs on: its config home's folder,
// whether that is the default one, and who chose it.
type Licence struct {
	spec.Account
	Dir     string
	Default bool
	By      string
}

// Starter is what a start takes from the machine.
type Starter interface {
	// Ready makes a's folders ready for a start, and clears what was asked
	// of its last run.
	Ready(ctx context.Context, a plan.Agent) (Folders, error)
	NewID() (string, error)
	// Env is what the runtime and skein's hooks are told of every start.
	Env(subagentModel string) map[string]string
	// Plugin is the folder of skein's plugin for a's session, "" where none
	// is passed, and what its hooks need in the settings file's environment
	// and nowhere else: c is who the session is, home its config home and
	// dir its folder.
	Plugin(ctx context.Context, a plan.Agent, c spec.HookCaller, home, dir string) (string, map[string]string, error)
	// MCP writes the MCP file a names into state, and is "" where a names
	// no servers.
	MCP(ctx context.Context, a plan.Agent, state string) (string, error)
	Licence(a plan.Agent) (Licence, error)
	// Settings writes a's settings file at path.
	Settings(ctx context.Context, a plan.Agent, s spec.SettingsSpec, path string) error
	// CannotCarry is whether agent's launcher cannot carry an account, and
	// that launcher's name.
	CannotCarry(agent string) (string, bool)
	// Away is whether home is a readable one other than the default, and
	// Lacks what it lacks that the default has.
	Away(home string) bool
	Lacks(home string) []string
}

// Spec writes a's settings and MCP files and returns its start's spec: the
// launch line, from roster.Effective alone.
func (c *Crew) Spec(ctx context.Context, a plan.Agent, prompt string) (spec.StartSpec, error) {
	f, e := c.Roster, a.Effective
	at, err := c.Start.Ready(ctx, a)
	if err != nil {
		return spec.StartSpec{}, err
	}
	startID, err := c.Start.NewID()
	if err != nil {
		return spec.StartSpec{}, err
	}
	// the fleet's own env first: skein's names are reserved, so none is lost
	env := map[string]string{}
	maps.Copy(env, e.Env)
	maps.Copy(env, map[string]string{"SKEIN_FLEET": f.Project, "SKEIN_PROJECT": f.Project, "SKEIN_AGENT": a.Name, "SKEIN_KIND": a.Kind,
		"SKEIN_START_ID": startID, roster.ConfigEnv: e.Hash, spec.EnvCores: strconv.Itoa(spec.SessionCores)})
	maps.Copy(env, c.Start.Env(e.SubagentModel))
	if at.Cache != "" {
		env[spec.EnvCache] = at.Cache
	}
	addDirs, err := f.AddDirs(c.Dirs, e.AddDirs)
	if err != nil {
		return spec.StartSpec{}, err
	}
	s := spec.StartSpec{Project: f.Project, Agent: a.Name, Kind: a.Kind, StartID: startID, Dir: at.Dir, Name: a.Name,
		Model: e.Model, Effort: e.Effort, Context: e.Context, RemoteControl: e.RemoteControl, Chrome: e.Chrome, Mode: e.Mode,
		AddDirs: append(addDirs, at.Scratch), Tmp: at.Tmp, Plugins: e.Plugins, Settings: filepath.Join(at.State, "settings.json"), Prompt: prompt}
	if s.Prompt == "" {
		s.Prompt = e.StartPrompt
	}
	s.Roster = filepath.Join(c.Tree.Dir(), formation.FileName)
	s.Wake, s.WakeMark = c.Wake(ctx, f.Project, a.Name)
	if s.MCPConfig, err = c.Start.MCP(ctx, a, at.State); err != nil {
		return spec.StartSpec{}, err
	}
	s.MCPBeside = s.MCPConfig != "" && !e.Strict()
	l, err := c.Start.Licence(a)
	if err != nil {
		return spec.StartSpec{}, fmt.Errorf("which config home it runs in: %w", err)
	}
	s.Home, s.Account, s.AccountBy = l.Home, l.Label, l.By
	s.PastAccountDialog = e.AccountDialogOr() == roster.AccountDialogResume
	if !l.Default {
		s.ConfigDir = l.Dir
	}
	// what the hook program reads of the session's environment, for a token
	// that stands in for it
	who := spec.HookCaller{Project: f.Project, Agent: a.Name, StartID: startID, Config: e.Hash,
		Home: s.Home, Account: s.Account, AccountBy: s.AccountBy}
	if s.Wake != "" {
		who.Carried = s.WakeMark
	}
	dir, asks, err := c.Start.Plugin(ctx, a, who, l.Dir, at.Dir)
	if err != nil {
		return spec.StartSpec{}, err
	}
	s.PluginDir = dir
	maps.Copy(env, asks)
	err = c.Start.Settings(ctx, a, spec.SettingsSpec{Allow: e.Allow, Deny: e.Deny, Env: env, RemoteControl: e.RemoteControl, StrictMCP: e.Strict(),
		Inbound: e.Inbound, PluginsEnabled: e.PluginsEnabled, SkillsEnabled: e.SkillsEnabled, ClaudeAISkills: e.ClaudeAISkills, Home: l.Dir, Dir: at.Dir}, s.Settings)
	if err != nil {
		return spec.StartSpec{}, err
	}
	return s, nil
}

// RefuseNoAccount refuses each start of p on a home other than the default
// where the agent's launcher cannot carry the account: it would start in
// the default home, on the wrong licence. Run before the folders are
// planned, so a refused start makes none.
func (c *Crew) RefuseNoAccount(p *plan.Plan) {
	for i, a := range p.Actions {
		if !a.Starts() || a.Acct.Home == "" {
			continue
		}
		launcher, cannot := c.Start.CannotCarry(a.Agent)
		if !cannot || !c.Start.Away(a.Acct.Home) {
			continue
		}
		p.Actions[i].Do, p.Actions[i].Then, p.Actions[i].Dispatch = plan.Refused, "", false
		p.Actions[i].Code, p.Actions[i].Guard = ending.Code(ending.Refused), ""
		p.Actions[i].Reason = fmt.Sprintf("the %s launcher cannot carry the account, so a start on home %s is refused: it would run on the default home", launcher, a.Acct.Home)
	}
}

// HomeDiffers is, once per home a start of p runs in, what that home lacks
// that the default home has. A warning, never a refusal.
func (c *Crew) HomeDiffers(p plan.Plan) []string {
	var out []string
	said := map[string]bool{}
	for _, a := range p.Actions {
		if !a.Starts() || a.Acct.Home == "" || said[a.Acct.Home] {
			continue
		}
		said[a.Acct.Home] = true
		out = append(out, c.Start.Lacks(a.Acct.Home)...)
	}
	return out
}
