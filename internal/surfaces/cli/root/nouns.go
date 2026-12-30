package root

// The nouns: skein fleet, team, agent and kind, each a command that lists
// what it names, with its verbs under it. A list only reads, and asks nothing.

import (
	"errors"
	"fmt"
	"maps"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/retired"
)

// noun gives c, which lists, its list said in full and its verbs.
func noun(c *cobra.Command, verbs ...*cobra.Command) *cobra.Command {
	list := &cobra.Command{
		Use:   names.List,
		Short: "The list, as " + names.Tool + " " + c.Name() + " alone gives it",
		Long:  strings.Replace(c.Long, "\n  "+names.Tool+" "+c.Name()+"\n", "\n  "+names.Tool+" "+c.Name()+" "+names.List+"\n", 1),
		Args:  cobra.NoArgs,
		RunE:  c.RunE,
	}
	if c.Name() == names.Fleet {
		list.Short = "The fleets on this computer"
	}
	list.Annotations = maps.Clone(c.Annotations) // its --json among them
	c.Flags().VisitAll(func(f *pflag.Flag) { list.Flags().AddFlag(f) })
	c.Args = verbOf
	c.AddCommand(list)
	c.AddCommand(verbs...)
	return c
}

// verbOf is a noun's Args: a word after it that is none of its verbs, which
// is a retired form, an agent's name with no verb, or a typo.
func verbOf(c *cobra.Command, args []string) error {
	if len(args) == 0 {
		return nil
	}
	words := append(names.Argv(pathOf(c)), args...)
	if _, ok := retired.Typed(words); ok {
		if asksJSON(c) { // the noun's own flag, so it is out of args
			words = append(words, dashJSON)
		}
		return refuseRetired(words)
	}
	err := unknownCommand(c, args)
	if c.Name() == names.Agent && len(closeTo(c, args[0])) == 0 {
		return errors.New(err.Error() + ". An agent's name goes after a verb: " + names.Tool + " " + names.Show + " " + args[0])
	}
	return err
}

// pathOf is c's words after skein, as names holds them, "" for skein alone.
func pathOf(c *cobra.Command) string {
	_, path, _ := strings.Cut(c.CommandPath(), " ")
	return path
}

// isUnder is whether c is the command path or one under it.
func isUnder(c *cobra.Command, path string) bool {
	at := pathOf(c)
	return at == path || strings.HasPrefix(at, path+" ")
}

func fleetCmd() *cobra.Command {
	return noun(&cobra.Command{
		Use:   names.Fleet,
		Short: "The fleets skein knows, and what acts on a whole one",
		Long: names.Expand(`Lists what needs you in every fleet, the oldest first, then each fleet in the
machine's registry: its agents counted and the roster it names. It marks each
whose skein.toml is missing, unreadable or renamed. Run a command on one from
anywhere with --fleet <name> or SKEIN_FLEET.

  skein fleet
  skein {up} --fleet acme`),
		RunE: func(c *cobra.Command, _ []string) error {
			return withDirs(func(d paths.Dirs) int { return cmd.Projects(c.Context(), d) })
		},
	}, initCmd(), upCmd(), downCmd(), overviewCmd(), checkCmd(), reportCmd(), usageCmd(), historyCmd(), forgetCmd())
}

// listing is c, which takes no argument and lists what list prints, as JSON
// where --json asks.
func listing(c *cobra.Command, list func(d paths.Dirs, asJSON bool) int) *cobra.Command {
	var asJSON bool
	c.RunE = func(*cobra.Command, []string) error {
		return withDirs(func(d paths.Dirs) int { return list(d, asJSON) })
	}
	ownJSON(c, &asJSON)
	return c
}

func teamsCmd() *cobra.Command {
	return noun(listing(&cobra.Command{
		Use:   names.Team,
		Short: "The fleet's teams, each with its lead and its agents",
		Long: names.Expand(`Each team of the roster: its lead, its share of the cap and the agents on it.
It only reads.

  skein team
  skein {team} core --lead hub`),
	}, func(d paths.Dirs, asJSON bool) int { return cmd.Teams(d, listed(), asJSON) }), teamShowCmd(), promoteCmd())
}

func teamShowCmd() *cobra.Command {
	var asJSON bool
	c := &cobra.Command{
		Use:   names.Last(names.TeamShow) + " <team>",
		Short: "One team: its lead, its agents and its share",
		Long: names.Expand(`The team as skein.toml has it: its lead, the agents on it, and its share of the
cap, which is how many of them may run at once. It only reads.

  skein {teamshow} core
  skein {teamshow} core --json`),
		Args: cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, a []string) error {
			return withDirs(func(d paths.Dirs) int { return cmd.ShowTeam(d, listed(), a[0], asJSON) })
		},
	}
	ownJSON(c, &asJSON)
	return c
}

func kindsCmd() *cobra.Command {
	return noun(listing(&cobra.Command{
		Use:   names.Kind,
		Short: "The kinds of agent, and where each is declared",
		Long: names.Expand(`Each kind an agent can be of: the fleet's own, a file under kinds, and skein's
starters. It only reads.

  skein kind
  skein {kindshow} builder`),
	}, func(d paths.Dirs, asJSON bool) int { return cmd.Kinds(d, listed(), asJSON) }), showCmd(true))
}

func agentsCmd() *cobra.Command {
	o := cmd.StatusOptions{Tree: true}
	c := &cobra.Command{
		Use:   names.Agent,
		Short: "Every agent and its state, and what acts on one",
		Long: names.Expand(`Draws the reporting tree, each agent with its state, one of the eleven skein
knows, read from the runtime's own reports for the agent. A session whose
reports cannot be read is unknown, with why, and never idle. While claude's
session list can't be read it ends failed (exit 1), and an agent no live record
speaks for is unknown. Beside the state is what matters of it: what it needs of
you, what holds its start, since when it is down, or its context. A tree taller
than the terminal folds a team into one row that counts it, and --team shows
that team alone. Sessions skein did not start are counted and left alone, and
--unmanaged lists them. {overview} is every agent in full, without the tree.
With --plain it is one line an agent and no tree: its name, kind, lead, state
and what matters of it, a tab between each, led by its fleet with --all-fleets.
It only reads.

  skein {status}
  skein {status} --team core
  skein {status} --all-fleets
  skein {status} --json
  skein {status} --unmanaged`),
	}
	saysStates(c, &o, func(*cobra.Command) string { return listed() })
	c.Flags().BoolVar(&o.Others, "unmanaged", false, "List the sessions skein did not start, not only count them")
	c.Flags().StringVar(&o.Team, "team", "", "Show one team's agents alone")
	c.Flags().BoolVar(&o.AllFleets, flagAllFleets, false, "Show the agents of every fleet skein knows, not of one")
	run := c.RunE
	c.RunE = func(c *cobra.Command, a []string) error {
		if err := oneFleet(c, o); err != nil {
			return err
		}
		o.Plain = is(c, flagPlain) && !o.Others // their list is lines already
		return run(c, a)
	}
	return noun(c, startCmd(), stopCmd(), parkCmd(), openCmd(), sendCmd(), runCmd(),
		addCmd(), adoptCmd(), updateCmd(), removeCmd(), renameCmd(), showCmd(false), diffCmd(), floorCmd())
}

// flagAllFleets has skein agent read every fleet, so no roster is looked for.
const flagAllFleets = "all-fleets"

// oneFleet refuses --all-fleets beside a flag that names one fleet or a part
// of one.
func oneFleet(c *cobra.Command, o cmd.StatusOptions) error {
	if c.Flags().Changed("team") && o.Team == "" {
		return errors.New("--team takes a team's name: " + names.Tool + " " + names.Team + " lists them")
	}
	if !o.AllFleets {
		return nil
	}
	for _, f := range []string{flagFleet, "file", "team"} {
		if c.Flags().Changed(f) {
			return errors.New("--" + flagAllFleets + " is every fleet and --" + f + " is of one: give one of them")
		}
	}
	return nil
}

// saysStates has c say every agent's state, of the roster from names, with the
// flags of the two that do.
func saysStates(c *cobra.Command, o *cmd.StatusOptions, from func(*cobra.Command) string) {
	c.RunE = func(c *cobra.Command, _ []string) error {
		o.File = from(c)
		o.Above = countRows // after from, which may say the count line itself
		return withDirs(func(d paths.Dirs) int { return cmd.Status(d, *o) })
	}
	ownJSON(c, &o.JSON)
	c.Flags().StringVar(&o.Format, "format", "", "The machine-readable shape, implying --json: "+strings.Join(cmd.Formats(), " or ")+" (default "+cmd.FormatSkein+")")
}

func overviewCmd() *cobra.Command {
	var o cmd.StatusOptions
	c := &cobra.Command{
		Use:   names.Last(names.Overview) + " [fleet]",
		Short: "The fleet's agents, their states and their machine",
		Long: names.Expand(`Each agent in the roster's order with its state, as {status} says it, then the
machine the fleet runs on. A fleet with nothing running is one line, and the
command that starts it. A name after it is --fleet's. It only reads.

  skein {overview}
  skein {overview} acme
  skein {overview} --json`),
		Args: fleetAfter,
	}
	o.Fleet = true
	saysStates(c, &o, file)
	return c
}

// fleetAfter is the arguments of a command that takes its fleet's name after it:
// none, or the one name, which is --fleet's from here on, so nothing reads the
// fleet from two places. Two names that differ are refused.
func fleetAfter(c *cobra.Command, args []string) error {
	if len(args) == 0 {
		return nil
	}
	if err := cobra.MaximumNArgs(1)(c, args); err != nil {
		return err
	}
	if args[0] == "" {
		return errors.New("the fleet's name is empty. Name one, or leave it out")
	}
	if had := fleetNamed(c); had != "" && had != args[0] {
		return fmt.Errorf("two fleets are named, %s and --%s %s: name one", args[0], flagFleet, had)
	}
	return c.Flags().Set(flagFleet, args[0])
}

// downCmd is fleet stop: every agent stood down, and the fleet off the
// Engine once none is left to run.
func downCmd() *cobra.Command {
	var o cmd.StopOptions
	c := acts(&cobra.Command{
		Use:   names.Last(names.Down) + " [fleet]",
		Short: "Close every agent once its work is saved and pushed",
		Long: names.Expand(`In an agent's session it stands down the agents under that agent alone, and says
so. A top agent's stands down every one.

It asks every running agent at once to stand down, except the one that ran the
command, then closes each as {stop} NAME does, the agents that report to a lead
before the lead. An agent with unsaved work is refused, with what the stop check
answered, and is left running (R3). It ends on one summary: who stood
down clean, who was refused and what each left unsaved, who was not running.

Exit 5 when any was refused, with the reason unsaved_work where it was over
unsaved work. The Engine goes on looking after the fleet of an agent left
running, and once none is left, its rounds of the fleet end. The Engine runs on
while another fleet needs it.

Before it asks, it marks each agent stopped (a row of the fleet's database),
so no round starts it again. The next {up} clears every mark.

  skein {down}
  skein {down} --wait 20m`),
		Args: fleetAfter,
		RunE: func(c *cobra.Command, _ []string) error {
			o.File, o.All = file(c), true
			return exitErr(cmd.Stop(o))
		},
	})
	c.Flags().DurationVar(&o.Wait, "wait", cmd.DefaultStopWait, "How long to wait for each to save its work and settle")
	return c
}

func forgetCmd() *cobra.Command {
	return asks(&cobra.Command{
		Use:   names.Last(names.Forget) + " <fleet>",
		Short: "Take a fleet off this computer's list; files stay",
		Long: names.Expand(`Removes the fleet's entry in the machine's registry and nothing else: its
skein.toml, its state folder and its worktrees stay. {init} in its folder
brings it back. While an agent of the fleet runs, or may, it is refused, exit
5, and names each. It asks first; with no terminal and no --yes it exits 2.

  skein {forget} acme`),
		Args: cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, a []string) error {
			return withDirs(func(d paths.Dirs) int { return cmd.ProjectsForget(c.Context(), d, a[0]) })
		},
	}, func(a []string) cmd.Question {
		return cmd.Question{Ask: "drop " + a[0] + " from the list", Noun: "dropping a fleet"}
	})
}

// historyCmd is the fleet's history (the ledger) as the Engine keeps it: --check checks it,
// and its lines are not listed yet.
func historyCmd() *cobra.Command {
	var o cmd.VerifyOptions
	var check bool
	c := &cobra.Command{
		Use:   names.Last(names.History) + " [fleet]",
		Short: "Check the history the Engine keeps, with --check",
		Long: names.Expand(`With --check it asks skein-engine for the fleet's history, as the Engine keeps it
in the fleet's database, and checks each machine's chain on its own: every
line's digest is its payload's, and every line is chained to the one before it.
It prints one line a machine, the chain whole with its head, or the line where
it breaks. It asks the Engine through its socket, never opens the database, and
only reads. Exits 0 when every chain holds, 1 when one breaks, 4 when the Engine
could not be read. Without --check it refuses: the history's lines are not
listed yet.

  skein {history} --check
  skein {history} --check --machine box`),
		Args: fleetAfter,
		RunE: func(c *cobra.Command, _ []string) error {
			if !check {
				return errors.New("the history's lines are not listed yet: " + names.Tool + " " + names.History + " --check checks it")
			}
			o.File = file(c)
			return withDirs(func(d paths.Dirs) int { return cmd.Verify(c.Context(), d, o) })
		},
	}
	c.Flags().BoolVar(&check, "check", false, "Check every machine's chain")
	c.Flags().StringVar(&o.Machine, "machine", "", "Check only this machine's chain")
	ownJSON(c, &o.JSON)
	return c
}

// showCmd is agent show, or kind show of a kind: the same reading, of an
// agent or of an instance of the kind.
func showCmd(kind bool) *cobra.Command {
	path, of, example := names.Show, "agent", "builder-2"
	if kind {
		path, of, example = names.KindShow, "kind", "reviewer"
	}
	short, lead := "Its config, each value with its file and line", ""
	if !kind {
		short = "Its status, its config and the last its session did"
		lead = `The agent as ` + names.Tool + ` ` + names.Status + ` has it, since when it is up, how full its context is and
the account it runs on, each unread where it can't be read. Then its config, and
the last 20 tool calls of its session, the newest last. Where its status can't be
read it shows the rest and exits 1.

`
	}
	o := cmd.ConfigOptions{Kind: kind}
	c := &cobra.Command{
		Use:   names.Last(path) + " <" + of + ">",
		Short: short,
		Long: lead + `An agent's settings come from machine.toml, skein.toml's [defaults], its
kind's kinds/<kind>.toml and its own agents/<name>.toml, the most specific
winning and the strictest limit holding. This is every value set for the ` + of + `,
with the file and line it came from, then the keys no level set, which Claude's
own defaults hold. The account row is always there: the pin, or auto, then the
config home a start runs in and its account now. It only reads.

  skein ` + path + ` ` + example + `
  skein ` + path + ` ` + example + ` --json`,
		Args: cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, a []string) error {
			o.File, o.Agent = file(c), a[0]
			d, _ := cmd.FoldersOrUnread() // unread, the roster's pin stands (R9): not withDirs
			if !kind {
				return exitErr(cmd.AgentShow(c.Context(), d, o))
			}
			return exitErr(cmd.ConfigShow(d, o)) //nolint:contextcheck // it reads files under no context
		},
	}
	ownJSON(c, &o.JSON)
	return c
}

func diffCmd() *cobra.Command {
	var o cmd.ConfigOptions
	c := &cobra.Command{
		Use:   names.Last(names.Diff) + " <agent>",
		Short: "Its settings against the ones it started with",
		Long: names.Expand(`Each field that changed since the agent's last start, by the hash the start
recorded, and what it takes: the next compaction, a restart and resume, or a
fresh start, the next round, for idle_timeout, or the next
start, for resume_max. Exits 0 whether or not something changed, which --json
says as differs, and 4 when no start recorded a config.

  skein {diff} builder-2`),
		Args: cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, a []string) error {
			o.File, o.Agent = file(c), a[0]
			dirs, _ := cmd.FoldersOrUnread() // unread, the roster's pin stands (R9): not withDirs
			return exitErr(cmd.ConfigDiff(dirs, o))
		},
	}
	return c
}

// floorCmd is agent brief: the brief a start gives an agent, or with --size
// its start context, by part.
func floorCmd() *cobra.Command {
	var asJSON, size bool
	c := &cobra.Command{
		Use:   names.Last(names.Floor) + " <agent>",
		Short: "What a start tells it",
		Long: names.Expand(`The brief skein gives the agent as it starts: the phase, who it is and answers
to, where it works, its run log and its last NOW line, then its instructions. It
is made now, as a start would make it, and what a start can't read says unread.

--size is the agent's whole start context instead, part by part: skein's brief
and skills, the plugins and the config home's skills the runtime lists, and the
runtime's own tool definitions and system prompt, each in tokens, estimated as
the bytes over skein.toml's [brief] chars_per_token (4 unset). Each part is read
before the roster's cuts and after them, as the agent starts. A part that can't
be read says unread, never 0, and the total says the start context is more than
it counts. It names the keys that cut what is on: plugins_enabled and
skills_enabled in the runtime block of the agent's or its kind's file, and
[brief] max_chars in skein.toml, which caps skein's brief. Both only read.

  skein {floor} builder-2
  skein {floor} builder-2 --size`),
		Args: cobra.ExactArgs(1),
	}
	c.RunE = func(c *cobra.Command, a []string) error {
		o := cmd.FloorOptions{File: file(c), Agent: a[0], JSON: asJSON}
		return withDirs(func(d paths.Dirs) int {
			if size {
				return cmd.Floor(d, o) //nolint:contextcheck // as on main: its reads are the hook's own
			}
			return cmd.AgentBrief(c.Context(), d, o)
		})
	}
	ownJSON(c, &asJSON)
	c.Flags().BoolVar(&size, "size", false, "Its whole start context by part, in tokens, not the brief's text")
	return c
}

// listed is the roster a list reads: file's, but where none is named and
// several are registered it asks nothing, and the load says how to name one.
func listed() string {
	if rosterFile == "" {
		return rosterName
	}
	return rosterFile
}
