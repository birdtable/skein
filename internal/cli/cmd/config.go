package cmd

// agent show, kind show and agent diff: an agent's effective config, every value
// with the file and line it came from, and what changed since the agent
// started. Both only read.

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/adapters/account"
	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/app/startconfig"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// ConfigOptions are agent show's, kind show's and agent diff's flags.
type ConfigOptions struct {
	File  string
	Agent string // the agent, or the kind where Kind is set
	Kind  bool   // kind show: Agent is a kind
	JSON  bool
}

// configOut is where show, diff and the split print: stdout as it is at
// the time, which the tests swap for a pipe.
func configOut() io.Writer {
	out, _ := con.Passthrough()
	return out
}

// loadTree reads every config file of the project at file and of this
// machine, under d, or says what is wrong with them, every line, and ends not ready.
func loadTree(d paths.Dirs, file string) (*roster.Tree, int) {
	return treeBy(d, file, rostertree.Load)
}

// keptTree is loadTree's tree kept while its files stand (rostertree.LoadKept),
// shared with every command that opens the fleet after it: a command that
// changes its tree takes loadTree's.
func keptTree(d paths.Dirs, file string) (*roster.Tree, int) {
	return treeBy(d, file, rostertree.LoadKept)
}

// treeBy is loadTree read through load.
func treeBy(d paths.Dirs, file string, load func(rostertree.Paths) (*roster.Tree, error)) (*roster.Tree, int) {
	t, kind, err := treeOr(d, file, load)
	if err != nil {
		return nil, ending.As(kind, ui.Die("%s", err))
	}
	return t, 0
}

// treeOr is treeBy saying nothing: a failure is its words, as an error, and
// the ending it takes.
func treeOr(d paths.Dirs, file string, load func(rostertree.Paths) (*roster.Tree, error)) (*roster.Tree, string, error) {
	mp, err := machine.ConfigPath(d)
	if err != nil {
		return nil, ending.Failed, fmt.Errorf("could not tell where machine.toml is: %w", err)
	}
	t, err := load(rostertree.Paths{Roster: file, Machine: mp, Dirs: d})
	if err != nil {
		return nil, ending.NotReady, errors.New(loadMessage(d, err))
	}
	return t, "", nil
}

// accountKey is the config key of the account.
const accountKey = "account"

// ConfigShow prints an agent's effective config, or an instance's of a
// kind, each value with its source.
func ConfigShow(d paths.Dirs, o ConfigOptions) int {
	t, code := loadTree(d, o.File)
	if t == nil {
		return code
	}
	if code := refuseNoun(t, o.Agent, o.Kind); code != 0 {
		return code
	}
	e, err := t.Resolve(o.Agent)
	if err != nil {
		return ending.As(ending.Usage, ui.Die("%s", err.Error()))
	}
	if o.JSON {
		return printJSON(e)
	}
	_, _ = io.WriteString(configOut(), showText(d, t, e)) //nolint:errcheck // a stdout that fails has no one to tell
	return 0
}

// showText is Show of e as this machine has it: where a start of it runs, and
// where its run logs are.
func showText(d paths.Dirs, t *roster.Tree, e roster.Effective) string {
	team := ""
	if a, ok := t.Formation.Agent(e.Agent); ok {
		team = a.Team
	}
	by := commandAccount(d, t.Formation.Project, e.Agent)
	if by != "" {
		// a command chose its home: show that, not the roster's pin
		e.Account = by
		e.Sources[accountKey] = []roster.Source{{File: "the command"}}
	}
	var at *account.Place
	if found, _, _, err := machineHomes(d); err == nil {
		pl := found.Place(e.Account)
		at = &pl
	}
	return Show(e, runsRow(t.Formation, team), at)
}

// commandAccount is the home a command put agent on while its binding says
// so (account_by = command), else "".
func commandAccount(d paths.Dirs, project, agent string) string {
	if project == "" || agent == "" {
		return ""
	}
	if b, err := bound.Read(rootCtx(), d, project, agent); err == nil && b.AccountBy == bound.AccountByCommand {
		return b.Home
	}
	return ""
}

// runsRow is where an agent on team reads its run logs, and the table that
// says so: config show's "run logs" row, "" when none does.
func runsRow(f *formation.Formation, team string) [2]string {
	r, at, ok := f.RunsFor(team)
	if !ok {
		return [2]string{}
	}
	return [2]string{r.Repo + ":" + r.Folder(), formation.FileName + " " + at}
}

// Show is config show's text: the set values, each with where it came from,
// where the agent's run logs are when runs is set, then the keys no level
// set, in one line. at is where a start runs, shown as the account row
// whether or not a level set it; nil leaves it out.
func Show(e roster.Effective, runs [2]string, at *account.Place) string {
	var b strings.Builder
	who := e.Agent
	if who == "" {
		who = "an instance of " + e.Kind
	}
	fmt.Fprintf(&b, "%s  kind %s  config %s\n\n", who, e.Kind, e.Hash)
	row := func(k, v, from string) {
		b.WriteString(strings.TrimRight(fmt.Sprintf("  %-16s %-34s %s", k, v, from), " ") + "\n")
	}
	row("fleet", e.Project, formation.FileName)
	for _, f := range roster.Fields(e) {
		if f.Name == accountKey && at != nil {
			accountRow(row, e, *at)
			continue
		}
		if f.Value == "" || f.Name == "instructions" || f.Name == "kind" {
			continue
		}
		var from []string
		for _, s := range e.Sources[f.Name] {
			from = append(from, s.String())
		}
		v := f.Value
		if len(v) > 34 {
			v = v[:31] + "..."
		}
		row(f.Name, v, strings.Join(from, ", "))
	}
	for i, in := range e.Instructions {
		k := "instructions"
		if i > 0 {
			k = ""
		}
		row(k, in.Path, in.Level)
	}
	if runs[0] != "" {
		row("run logs", runs[0], runs[1])
	}
	u := roster.Unset(e)
	if at != nil {
		u = slices.DeleteFunc(u, func(k string) bool { return k == accountKey })
	}
	if len(u) > 0 {
		fmt.Fprintf(&b, "\n  unset, so Claude's own: %s\n", strings.Join(u, ", "))
	}
	for _, n := range e.Notes {
		fmt.Fprintf(&b, "  note: %s\n", n)
	}
	for _, u := range e.Unread {
		fmt.Fprintf(&b, "  unread: %s\n", u)
	}
	return b.String()
}

// accountRow is the account row: the pin, or auto, then the home it picks
// and that home's account, "auto → default (account-3)", from the file
// that set it, or cswap when the account is its active one.
func accountRow(row func(k, v, from string), e roster.Effective, at account.Place) {
	pin := e.Account
	if pin == "" {
		pin = account.Auto
	}
	v := pin + " → unread"
	if at.Err == nil {
		v = pin + " → " + at.Home + " (" + at.AccountOr() + ")"
	}
	var from []string
	for _, s := range e.Sources[accountKey] {
		if s.File == "the command" {
			// the binding says a command chose it
			v = strings.Replace(v, pin, pin+" (from the command)", 1)
			continue
		}
		from = append(from, s.String())
	}
	if at.Active {
		from = append(from, "cswap active")
	}
	if len(from) == 0 {
		from = append(from, "skein's default")
	}
	row("account", v, strings.Join(from, ", "))
	if at.Err != nil {
		row("", account.Pathless(at.Err), "")
	}
}

// DiffReport is what agent diff read, the diff of its --json answer.
type DiffReport struct {
	Schema  int             `json:"schema"`
	Agent   string          `json:"agent"`
	Started string          `json:"started"`
	Now     string          `json:"now"`
	Changes []roster.Change `json:"changes"`
	// Differs is whether the two configs do, null where it was not read.
	Differs *bool `json:"differs"`
	// Unread is why there is nothing to compare against: started is then ""
	// and changes empty, never a diff against nothing.
	Unread string `json:"unread,omitempty"`
}

// ConfigDiff compares an agent's effective config with the one it was last
// started with, by the hash the start recorded. It exits 0 whether or not
// they differ, which it says. Where no start recorded one it ends not ready,
// and where it could not be read, failed: never "the same" (R5).
func ConfigDiff(d paths.Dirs, o ConfigOptions) int {
	t, code := loadTree(d, o.File)
	if t == nil {
		return code
	}
	now, err := t.Resolve(o.Agent)
	if err != nil {
		return ending.As(ending.Usage, ui.Die("%s", err.Error()))
	}
	if now.Agent == "" {
		return ending.As(ending.Usage, ui.Die("%s is a kind: diff an instance by the name run gave it", o.Agent))
	}
	ui.Fleet.Store(t.Formation.Project)
	was, err := startconfig.Started(rootCtx(), d, t.Formation.Project, o.Agent)
	if err != nil {
		ui.Detailed.Store(&ui.Detail{Diff: DiffReport{Schema: 1, Agent: o.Agent, Now: now.Hash, Changes: []roster.Change{}, Unread: err.Error()}})
	}
	if errors.Is(err, startconfig.ErrNotStarted) {
		return ending.As(ending.NotReady, ui.Die("%s: config %s now, and %v", o.Agent, now.Hash, err))
	}
	if err != nil {
		return ending.As(ending.Failed, ui.Die("could not read the config %s started with: %v", o.Agent, err))
	}
	changes := roster.Diff(was, now)
	if by := commandAccount(d, t.Formation.Project, o.Agent); by != "" {
		for i, c := range changes {
			if c.Field == accountKey {
				changes[i].Old = by + " (from the command)"
				changes[i].Applies = "from its next start after a stop; until then it runs on the command's account"
			}
		}
	}
	differs := len(changes) > 0
	ui.Detailed.Store(&ui.Detail{Diff: DiffReport{Schema: 1, Agent: o.Agent, Differs: &differs, Started: was.Hash, Now: now.Hash, Changes: append([]roster.Change{}, changes...)}})
	_, _ = io.WriteString(configOut(), diffText(o.Agent, was.Hash, now.Hash, changes)) //nolint:errcheck // a stdout that fails has no one to tell
	if differs {
		ui.AddOutcome(o.Agent, ui.ResultDiffers, "")
		return 0
	}
	ui.AddOutcome(o.Agent, ui.ResultSame, "")
	return 0
}

func diffText(agent, was, now string, changes []roster.Change) string {
	if len(changes) == 0 {
		return fmt.Sprintf("%s  config %s, as it started\n", agent, now)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s  config %s → %s\n\n", agent, was, now)
	for _, c := range changes {
		old, nw := cmp.Or(c.Old, "unset"), cmp.Or(c.New, "unset")
		fmt.Fprintf(&b, "  %-16s %s → %s   %s\n", c.Field, old, nw, c.Applies)
	}
	return b.String()
}
