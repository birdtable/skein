package root

import (
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/birdtable/skein/internal/kernel/names"
)

// A flagMeaning is what one flag's name means on every command that takes it:
// the type of its value, the meaning, and those commands. everywhere is a flag
// skein gives a command itself, or a global one.
type flagMeaning struct {
	kind, means string
	on          []string
}

const everywhere = "every command"

// flagMeanings is each flag's one meaning. A command that takes a name listed
// here is added to its row only where it means the same there; for anything
// else the flag takes another name.
func flagMeanings() map[string]flagMeaning {
	all := []string{everywhere}
	return map[string]flagMeaning{
		// the global ones, and those skein gives a command by what it does
		"file":     {"string", "the skein.toml to read", all},
		"fleet":    {"string", "the registered fleet to act on, never a new one's name", all},
		"project":  {"string", "the old name of --fleet, refused", all},
		"dry-run":  {"bool", "say what would happen, and change nothing", all},
		"apply":    {"bool", "nothing: a command acts without it", all},
		"yes":      {"bool", "answer the command's question in advance", all},
		"json":     {"bool", "the machine-readable form", all},
		"plain":    {"bool", "print as into a pipe", all},
		"no-color": {"bool", "print no color", all},
		"no-input": {"bool", "ask nothing", all},
		"quiet":    {"bool", "leave out the lines on the way", all},
		"debug":    {"bool", "say how long each read took", all},
		"version":  {"bool", "print this build", all},
		"help":     {"bool", "the command's help", all},

		"account":     {"string", "the account to run on, for this command", []string{names.Run, names.Start, names.Up}},
		"again":       {"bool", "run it though it is done already", []string{names.Job, names.Warm}},
		"agent":       {"string", "an agent's name", []string{names.Job + " history"}},
		"agents":      {"int", "how many agents", []string{names.Init}},
		"all-fleets":  {"bool", "every fleet skein knows", []string{names.Agent, names.Agent + " list"}},
		"as":          {"string", "the agent it becomes", []string{names.Adopt}},
		"backup":      {"string", "a backup, by its file's name", []string{names.Restore}},
		"body-file":   {"string", "the file the text is read from", []string{names.Send, names.Log + " " + names.Now}},
		"branch":      {"string", "the branch of the worktree", []string{names.Start, names.Run}},
		"cap":         {"int", "the most agents that may run", []string{names.Promote}},
		"capacity":    {"string", "the machine profile to fit agents on", []string{names.Doctor}},
		"check":       {"bool", "judge it, and end by the verdict", []string{names.History, names.Report}},
		"closed":      {"bool", "the session has ended", []string{names.Adopt}},
		"context":     {"int", "a context size in tokens", []string{names.Add}},
		"decides":     {"string", "the question the note answers", []string{names.Send}},
		"detach":      {"bool", "run it in a session of its own", []string{names.Job}},
		"dir":         {"bool", "keep the session's folder as the agent's", []string{names.Adopt}},
		"edges":       {"bool", "list the linked adapters", []string{names.Doctor}},
		"effort":      {"string", "an agent's effort", []string{names.Add}},
		"follow":      {"bool", "print each new line until interrupted", []string{names.EngineLogs}},
		"format":      {"string", "the machine-readable shape", []string{names.Agent, names.Agent + " list", names.Overview}},
		"fresh":       {"bool", "a new session, not a resumed one", []string{names.Start}},
		"from":        {"string", "the folder to read from", []string{names.Restore}},
		"held":        {"bool", "the notes held for the agent", []string{names.Send}},
		"hosted":      {"bool", "the forge's proof", []string{names.Proven}},
		"keep":        {"int", "how many to keep", []string{names.Backup}},
		"kind":        {"string", "an agent's kind", []string{names.Add, names.Adopt}},
		"lead":        {"string", "a team's lead", []string{names.Promote}},
		"machine":     {"string", "a machine's name", []string{names.History}},
		"machine-db":  {"bool", "the machine's own database", []string{names.Restore}},
		"model":       {"string", "an agent's model", []string{names.Add}},
		"name":        {"string", "the name of what is made", []string{names.Init}},
		"opinion":     {"string", "the agent whose opinion was taken", []string{names.Send}},
		"past-limit":  {"bool", "start though the account is at its limit", []string{names.Run, names.Start, names.Up}},
		"park-first":  {"bool", "the old name of --pause-first, refused", []string{names.EngineStop}},
		"pause-first": {"bool", "pause the idle agents first", []string{names.EngineStop}},
		"pin":         {"string", "the skein version a fleet pins", []string{names.Init}},
		"repo":        {"string", "a repo, as owner/name", []string{names.Add, names.Adopt, names.Init}},
		"reports-to":  {"string", "an agent's parent", []string{names.Add, names.Adopt}},
		"resources":   {"bool", "memory and CPU", []string{names.Usage}},
		"run-id":      {"string", "the detached run this is", []string{names.Job}},
		"share":       {"float64", "a team's share of the cap", []string{names.Promote}},
		"shell":       {"bool", "run it through the caller's shell", []string{names.Job}},
		"since":       {"string", "from then on: 18:00, 12h, or a date and time", []string{names.Report, names.Job + " history"}},
		"start":       {"string", "when an agent starts", []string{names.Add}},
		"summary":     {"string", "what an agent is responsible for", []string{names.Add}},
		"team":        {"string", "a team's name", []string{names.Agent, names.Agent + " list", names.Stop, names.Add, names.Adopt}},
		"ticket":      {"string", "the ticket a note is about", []string{names.Send}},
		"tier":        {"string", "a tier of the gate", []string{names.Proven}},
		"timeout":     {"duration", "give up watching after this long; what is watched goes on", []string{names.Job + " wait"}},
		"to":          {"string", "the folder to write to", []string{names.Backup, names.Export}},
		"unmanaged":   {"bool", "the sessions skein did not start", []string{names.Agent, names.Agent + " list"}},
		"wait":        {"duration", "how long to wait before giving up", []string{names.Run, names.Stop, names.Down, names.Park}},
		"withdraw":    {"string", "a held note's id, to take back", []string{names.Send}},
		"with-agents": {"bool", "stop the running agents first", []string{names.EngineStop}},
	}
}

// eachFlag is do for every flag of c and of the commands below it, on the
// command that defines it.
func eachFlag(c *cobra.Command, do func(on string, f *pflag.Flag)) {
	on := strings.TrimPrefix(strings.TrimPrefix(c.CommandPath(), names.Tool), " ")
	c.LocalNonPersistentFlags().VisitAll(func(f *pflag.Flag) { do(on, f) })
	c.PersistentFlags().VisitAll(func(f *pflag.Flag) { do(on, f) })
	for _, sub := range c.Commands() {
		if sub.Name() != "completion" && !sub.DisableFlagParsing { // cobra's own, and lines that are another program's
			eachFlag(sub, do)
		}
	}
}

// Every flag of every command is a row of one table, takes the row's type and
// is on a command the row names; and no row names a flag or a command that is
// not there.
//
// What it costs when this fails: --machine is a name on one command and a yes
// on another, or --since takes 18:00 here and refuses it there, and a person
// learns a flag twice.
func TestAFlagsNameMeansOneThing(t *testing.T) {
	t.Parallel()
	table, taken := flagMeanings(), map[string][]string{}
	eachFlag(newRoot("", ""), func(on string, f *pflag.Flag) {
		row, ok := table[f.Name]
		taken[f.Name] = append(taken[f.Name], on)
		switch {
		case !ok:
			t.Errorf("skein %s --%s is in no row of flagMeanings: give it one, or take a flag that means it", on, f.Name)
		case f.Value.Type() != row.kind:
			t.Errorf("skein %s --%s takes a %s, and --%s is a %s, %s", on, f.Name, f.Value.Type(), f.Name, row.kind, row.means)
		case !slices.Contains(row.on, everywhere) && !slices.Contains(row.on, on):
			t.Errorf("skein %s takes --%s, which means %s: add the command to its row if that is what it means there", on, f.Name, row.means)
		}
	})
	for name, row := range table {
		for _, on := range row.on {
			if on != everywhere && !slices.Contains(taken[name], on) || len(taken[name]) == 0 {
				t.Errorf("--%s has a row for skein %s, which does not take it", name, on)
			}
		}
	}
}
