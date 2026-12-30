package root

// skein's commands, each named from package names.

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/birdtable/skein/internal/cli/cmd"
	domainroster "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/hook"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/retired"
)

// addCommands is a function so the tests can build the real tree.
func addCommands(root *cobra.Command, version, commit string) {
	for _, c := range []*cobra.Command{fleetCmd(), teamsCmd(), agentsCmd(), kindsCmd(), engineCmd()} {
		c.GroupID = groupMain
		root.AddCommand(c)
	}
	for _, c := range []*cobra.Command{doctorCmd(), pruneCmd(), dataCmd(), versionCmd(version, commit)} {
		c.GroupID = groupMac
		root.AddCommand(c)
	}
	for _, c := range []*cobra.Command{jobCmd(), logCmd(), warmCmd(), assignCmd()} {
		c.GroupID = groupAgents
		root.AddCommand(c)
	}
	// hidden, since a program calls each: an agent's forge command and its wait
	// for CI, a runtime's hook, the push hook's question and skein job's own step
	for _, c := range []*cobra.Command{hookCmd(), provenCmd(), forgeCmd(), ciCmd(), confineCmd()} {
		c.Hidden = true
		root.AddCommand(c)
	}
}

// stub is a command this build declares and does not do.
func stub(c *cobra.Command) *cobra.Command {
	c.RunE = func(c *cobra.Command, _ []string) error {
		return exitErr(cmd.NotBuilt(strings.TrimPrefix(c.CommandPath(), c.Root().Name()+" ")))
	}
	return notBuilt(c)
}

// notBuilt says in c's help that c refuses: its one line and the first of
// its help, then what the design has it do.
func notBuilt(c *cobra.Command) *cobra.Command {
	c.Short += " (not built)"
	c.Long = "Not built: it refuses, changes nothing and exits 1. What it is for:\n\n" + c.Long
	return c
}

// initCmd is fleet init: a new fleet's skein.toml where the folder has none,
// and this machine made ready for the one that is there, which is never
// written over.
func initCmd() *cobra.Command {
	var o cmd.InitOptions
	c := acts(&cobra.Command{
		Use:        names.Last(names.Init) + " [<folder>]",
		SuggestFor: []string{"install"}, // the scaffold's name for it
		Short:      "Set up a fleet here; writes skein.toml only if there is none",
		Long: names.Expand(`In a folder with no skein.toml it writes one with one builder, launcher tmux
and cap 1, and the first run log, docs/runs/<date>.md. At a terminal it asks
for the fleet's name, the repo and the agents that no flag gave. In a folder
with one it never writes over it.

In both it makes this machine ready for the fleet: it writes skein's plugin and
registers the fleet in the machine's registry, each a line of its dry run. {up}
takes any of these steps still missing. It starts nothing: {up} does.
skein signs nobody in (R6) and never writes ~/.claude.json, and it prints every
other step as the line for a person to type: the clones, the worktrees and
trust. Each folder an agent's add_dirs names that is not there is one step: the
clone when it is a repo's main clone (repos/<owner>/<name> under home),
otherwise the folder to make. {check} warns about the same folders.

The folder is <folder>, or the one --file or --fleet names, or this one.

  skein {init}
  skein {init} --name tidy --repo me/tidy
  skein {init} ~/fleets/acme`),
		Args: cobra.MaximumNArgs(1),
		RunE: func(c *cobra.Command, a []string) error {
			roster, there, err := initAt(c, a)
			if err != nil {
				return err
			}
			if there {
				for _, f := range []string{"name", "repo", "pin", "agents"} {
					if c.Flags().Changed(f) {
						return errors.New(roster + " is there already, and --" + f + " is for a new one: leave it out")
					}
				}
				return exitErr(cmd.Setup(c.Context(), cmd.SetupOptions{File: roster}))
			}
			o.Dir = filepath.Dir(roster)
			if o.Repo == "" {
				o.Repo = cmd.OriginOf(c.Context(), o.Dir)
			}
			if cmd.CanAsk() {
				set, ok := cmd.AskInit(initAsker(), o, c.Flags().Changed)
				if !ok {
					return nil
				}
				if !answer(c, set) {
					return exitErr(ending.Code(ending.Usage))
				}
			}
			return exitErr(cmd.Init(c.Context(), o))
		},
	})
	c.Flags().StringVar(&o.Project, "name", "", "The new fleet's name (default: its folder's)")
	c.Flags().StringVar(&o.Repo, "repo", "", "The owner/name its agents work in (default: the folder's origin, else me/<name>)")
	c.Flags().StringVar(&o.Pin, "pin", cmd.InitPin, "The skein version the fleet pins")
	c.Flags().IntVar(&o.Team, "agents", 1, "How many agents: 1 is a builder; 3 a lead, a builder and e2e")
	return c
}

// initAt is the skein.toml init's line means, and whether it is there: the
// folder it names, the --file or --fleet it was given, or this folder. A
// fleet only the environment or the registry names is not one: init is of
// the folder it runs in.
func initAt(c *cobra.Command, a []string) (roster string, there bool, err error) {
	roster = domainroster.FileName
	named := c.Flags().Changed("file") || c.Flags().Changed(flagFleet)
	switch {
	case len(a) == 1 && named:
		return "", false, errors.New("give the folder, or --file or --fleet, and not both")
	case named:
		roster = rosterFile
	case len(a) == 1 && filepath.Base(a[0]) == domainroster.FileName:
		roster = a[0]
	case len(a) == 1:
		roster = filepath.Join(a[0], domainroster.FileName)
	}
	switch _, err := os.Stat(roster); {
	case err == nil:
		return roster, true, nil
	case errors.Is(err, fs.ErrNotExist) && !named:
		return roster, false, nil
	default:
		return "", false, err
	}
}

func addCmd() *cobra.Command {
	var o cmd.AddOptions
	c := acts(&cobra.Command{
		Use:   names.Last(names.Add) + " <name> --kind <kind>",
		Short: "Add an agent to skein.toml",
		Long: names.Expand(`Adds a line under [agents] in skein.toml. A kind the fleet has no
kinds/<kind>.toml for gets one, from skein's starter of that name (builder,
e2e, lead, reviewer) or a blank template. It starts nothing: skein {start} or
skein {up} does.

  skein {add} e2e --kind e2e
  skein {add} builder-2 --kind builder --team core`),
		Args: cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, a []string) error {
			o.File, o.Name = file(c), a[0]
			return withDirs(func(d paths.Dirs) int { return cmd.Add(d, o) })
		},
	})
	c.Flags().StringVar(&o.Kind, "kind", "", "Its kind: a kinds/<kind>.toml, or one of skein's starters")
	c.Flags().StringVar(&o.Repo, "repo", "", "The owner/name it works in (default: the first agent's)")
	c.Flags().StringVar(&o.Team, "team", "", "The team it joins (default: none)")
	c.Flags().StringVar(&o.ReportsTo, "reports-to", "", "Its parent (default: its team's lead, or the operator)")
	c.Flags().StringVar(&o.Model, "model", "", "Its model, written to agents/<name>.toml")
	c.Flags().StringVar(&o.Effort, "effort", "", "Its effort (low, medium, high, xhigh or max), written to agents/<name>.toml")
	c.Flags().IntVar(&o.Context, "context", 0, "Its context size in tokens, written to agents/<name>.toml")
	c.Flags().StringVar(&o.Summary, "summary", "", "What it is responsible for, one line, in its roster line")
	c.Flags().StringVar(&o.Start, "start", "", "on-demand for an agent that waits for a note, in its roster line")
	_ = c.MarkFlagRequired("kind")
	return c
}

func promoteCmd() *cobra.Command {
	var o cmd.TeamOptions
	c := acts(&cobra.Command{
		Use:   names.Last(names.Promote) + " <team>",
		Short: "Make a team, or change its lead, share or cap",
		Long: names.Expand(`For a new team it promotes a small fleet: writes [teams.<team>] in skein.toml,
adds a lead of skein's starter kind lead, and puts every agent on no team on the
team, under the lead. skein {add} --team grows the team after.

For a team that is there, --lead names one of its agents, or one on no team, to
lead it. The new lead reports to whoever the old one did, and the old one and
the agents under it report to the new one. --share sets the team's share.

Each agent keeps its name, its worktree and its session, and its config hash:
team and reports_to are not in it, so the move restarts nothing. A new --cap
changes every agent's config, and it then restarts each running one, after its
stand-down, on the session it had.

  skein {team} core
  skein {team} core --lead shop-lead --cap 3
  skein {team} core --lead builder-2`),
		Args: cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, a []string) error {
			o.File, o.Team = file(c), a[0]
			if !c.Flags().Changed("lead") { // a new team's lead is called lead, and one that is there keeps its own
				o.Lead = ""
			}
			if !c.Flags().Changed("share") {
				o.Share = 0
			}
			return exitErr(cmd.Team(c.Context(), o))
		},
	})
	c.Flags().StringVar(&o.Lead, "lead", "lead", "Who leads the team")
	c.Flags().Float64Var(&o.Share, "share", 1.0, "The team's share of the cap, above 0 and at most 1")
	c.Flags().IntVar(&o.Cap, "cap", 0, "The fleet's new cap (default: as it is)")
	return c
}

func adoptCmd() *cobra.Command {
	var o cmd.AdoptOptions
	c := acts(&cobra.Command{
		Use:   names.Last(names.Adopt) + " <session-id|name> --as <agent>",
		Short: "Take over a Claude session started by hand",
		Long: names.Expand(`Finds the session in claude agents --json, in every config home, by its id,
its background id or its name. An interactive session that has exited, which
that list no longer holds, is found in the config homes' session records and
said to have exited. Adds the agent's line under [agents] and binds
it to the session, so its next start resumes the conversation. An agent the
roster has already keeps its line and is bound, unless a live session has it.
A session that works outside the fleet's home is refused, or imported where
it is with --dir. The session goes on where it runs: skein
starts and closes nothing it did not start. With --closed the session has
ended: it is found by its full id in the transcripts of every config home
(projects/*/<id>.jsonl), refused if Claude's list names it, and the agent's
next start resumes that file by its path, from the agent's own folder.

  skein {adopt} poc --as builder
  skein {adopt} 6f1c2a9e-... --as web --kind builder --dir`),
		Args: cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, a []string) error {
			o.File, o.Session = file(c), a[0]
			return exitErr(cmd.Adopt(o))
		},
	})
	c.Flags().StringVar(&o.As, "as", "", "The agent it becomes")
	c.Flags().StringVar(&o.Kind, "kind", "", "Its kind: a kinds/<kind>.toml, or one of skein's starters (default: builder, or the kind its line has)")
	c.Flags().StringVar(&o.Repo, "repo", "", "The owner/name it works in (default: the first agent's)")
	c.Flags().StringVar(&o.Team, "team", "", "The team it joins (default: none)")
	c.Flags().StringVar(&o.ReportsTo, "reports-to", "", "Its parent (default: its team's lead, or the operator)")
	c.Flags().BoolVar(&o.Dir, "dir", false, "Import a session outside the fleet's home in its folder, as the agent's dir")
	c.Flags().BoolVar(&o.Closed, "closed", false, "The session has ended: find it by its transcript in the config homes, and resume it by that path wherever the agent's folder is")
	_ = c.MarkFlagRequired("as")
	return c
}

func removeCmd() *cobra.Command {
	return asks(&cobra.Command{
		Use:   names.Last(names.Remove) + " <agent>",
		Short: "Stand it down, then take it out of skein.toml",
		Long: names.Expand(`Stands the agent down first if it runs, and refuses while it has work that is
not committed and pushed, saying what (R3). Then takes its line out of
skein.toml. A team left with fewer than two agents is a team no more: its
table goes, and the one who stays is solo. Its folder in skein's state (its
binding, scratch and inbox) goes as {prune} takes an orphan's, unless it holds
work no remote has. Its worktree and its agents/<name>.* stay where they are.
It shows all that, then asks; with no terminal and no --yes it exits 2.

  skein {remove} e2e --dry-run
  skein {remove} e2e`),
		Args: cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, a []string) error {
			return exitErr(cmd.Remove(cmd.RemoveOptions{File: file(c), Name: a[0]}))
		},
	}, func(a []string) cmd.Question {
		return cmd.Question{Ask: "take " + a[0] + " out of the roster", Noun: "a removal"}
	})
}

func pruneCmd() *cobra.Command {
	var o cmd.PruneOptions
	return asks(&cobra.Command{
		Use:   names.Prune,
		Short: "Free disk: old agent scratch and unused folders",
		Long: names.Expand(`Lists what of the fleet's agents' folders in skein's state may go: an
agent's scratch and tmp untouched for [disk] scratch_days in machine.toml (7 unless
set), and the whole folder of an agent the roster no longer names, with its
size and when it was last touched. Nothing goes that holds a change not
committed or a commit no remote holds, nor a live agent's folder (R3), nor
anything that could not be read, and each thing kept says why. Then it asks;
with no terminal and no --yes it exits 2. An agent's is refused.

  skein {prune}
  skein {prune} --dry-run
  skein {prune} --yes`),
		Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			o.File = file(c)
			return exitErr(cmd.Prune(o))
		},
	}, func([]string) cmd.Question { return cmd.Question{Ask: "delete what is listed", Noun: "a prune"} })
}

func renameCmd() *cobra.Command {
	return acts(&cobra.Command{
		Use:   names.Last(names.Rename) + " <agent> <new-name>",
		Short: "Rename an agent; refused while it runs",
		Long: names.Expand(`Refuses while the agent runs or has work that is not committed and pushed
(R3). Then moves its skein.toml line, the reports_to and lead lines that name
it, its agents/<name>.* files, its state folder with its session, and its
worktree (git worktree move). Its branch stays, and so do the branches of its
open pull requests; new work is on skein/<new-name>.

  skein {rename} builder-2 fixer-1 --dry-run
  skein {rename} builder-2 fixer-1`),
		Args: cobra.ExactArgs(2),
		RunE: func(c *cobra.Command, a []string) error {
			return exitErr(cmd.Rename(cmd.RenameOptions{File: file(c), Old: a[0], New: a[1]}))
		},
	})
}

func updateCmd() *cobra.Command {
	var o cmd.UpdateOptions
	c := acts(&cobra.Command{
		Use:   names.Last(names.Update) + " <name> --lead <agent>",
		Short: "Change who an agent reports to",
		Long: names.Expand(`Writes the agent's reports_to in skein.toml. --lead operator has it report to
nobody but you. A lead that is under the agent already is refused, since each
would report to the other. The agent keeps its team, its worktree and its
session, and nothing restarts: it reads who it reports to at its next start.

  skein {update} builder-2 --lead shop-lead --dry-run
  skein {update} builder-2 --lead shop-lead`),
		Args: cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, a []string) error {
			o.File, o.Name = file(c), a[0]
			return withDirs(func(d paths.Dirs) int { return cmd.Update(c.Context(), d, o) })
		},
	})
	c.Flags().StringVar(&o.Lead, "lead", "", "Who the agent reports to")
	_ = c.MarkFlagRequired("lead") //nolint:errcheck // it fails for a flag the command lacks, and the line above adds it
	return c
}

func upCmd() *cobra.Command {
	var o cmd.PlanOptions
	c := acts(&cobra.Command{
		Use:        names.Last(names.Up) + " [fleet]",
		SuggestFor: []string{"apply"}, // the scaffold's name for it
		Short:      "Start every agent; crashes restart until you stop it",
		Long: names.Expand(`Starts what is declared and not running, and starts again what crashed. An
agent idle at least its idle_timeout is asked to stand down and left off,
and closed once it has settled clean and pushed (R3): never one imported,
or with idle_timeout never or unset, and never one whose last stand-down was
refused over unsaved work until it works again. While a start waits for room
(the cap, the machine, memory, its team's share or its kind's max), the agent
idle longest at its prompt in that scope is paused at once, once idle 30s, and
any other there idle past its park_after (default 3m), one pause a waiter until
it lands: closed with no stand-down, its worktree
and conversation kept, until {start} or a note resumes it ({park}). A top agent,
a lead with an agent running or queued under it, and an imported agent are never
paused nor stood down idle. {up} leaves an off agent off; {start}, or a note sent to it, wakes it. {stop} stands an agent down by hand. Every
start checks the cap, the team's share, a kind's max, the phase, the machine
cap, memory and the account first (R4), in the queue's order: a crashed
agent's restart, then priority, then who queued first, then the roster's.
While claude's session list can't be read, nothing starts and it ends failed (exit 1).
With --dry-run it is the plan alone: each difference between the roster and
what runs, with the action that closes it and the rule behind it, each start
with the config home and account it runs on.

From then on skein's Engine, one per user on the machine, looks after the
fleet: it plans and applies again whenever room may have freed, an agent fell or
skein.toml changed, reading the file again each round, until {down}, or until
the last agent running is stopped or paused. {start} NAME has it look after
the fleet too, and leaves every agent nobody asked for off. The Engine runs
one loop per fleet, with this shell's PATH, HOME and the launcher's and
runtime's settings, and a command that needs the fleet's turn while a round
holds it ends busy (exit 3) and says so. A loop that ends runs again within
ten seconds; one that ended too often is started again by {up}, a person's.

It starts the Engine where none runs: skein-engine from this skein's folder,
never from PATH, and where it is not there, as after go install, it says so.
It says whether the Engine starts at login, which it never changes: that is
off until {engine} enable turns it on, and while it is off the Engine stops by
itself when nothing needs it.

{up} starts every agent {stop} or {down} marked stopped, and clears
the mark. It starts the agents {engine} stop --pause-first paused too; one
paused for any other reason stays paused.

In an agent's session it acts on that agent and the agents under it alone, the
marks it clears among them, and says so. Where the Engine did not look after
the fleet yet, the agents outside that tree that don't run are left off, as
{start} NAME leaves them. A top agent's acts on every one.

  skein {up} --dry-run
    would start      builder-2  declared, not running  · home work (account-1)
  skein {up}
  skein {up} acme`),
		Args: fleetAfter,
		RunE: func(c *cobra.Command, _ []string) error {
			o.File = file(c)
			if is(c, flagDryRun) && !o.PastLimit && o.Account == "" {
				// asked for as a preview it is the plan alone
				return withDirs(func(d paths.Dirs) int { return cmd.Plan(d, o) })
			}
			return withDirs(func(d paths.Dirs) int { return cmd.Up(d, o) })
		},
	})
	c.Flags().BoolVar(&o.PastLimit, "past-limit", false, pastLimitHelp+" (first round only)")
	c.Flags().StringVar(&o.Account, "account", "", accountHelp+", for the agents this command starts")
	return c
}

func doctorCmd() *cobra.Command {
	var o cmd.DoctorOptions
	var edges bool
	var capacity string
	c := &cobra.Command{
		Use:   names.Doctor,
		Short: "Is this computer ready for skein; checks only",
		Long: names.Expand(`Reads the claude skein would run and whether its version is one skein has read,
every Claude config home (cswap's profiles, machine.toml's [accounts], the
default) with the built-in settings skein relies on in each, the account
switcher, machine.toml and the account guard, and under each home the agents of
the roster in this folder that start in it. It says the free disk and its floor,
each agent's scratch and tmp, and the size of the build caches every fleet
shares, which skein never cleans. It changes nothing, and never a
setting of Claude's. --edges lists every adapter skein links, whether the
roster names it, and the outside calls it made in the last week, from the
record. --capacity says how many agents of each role fit on a machine
machine.toml's [profiles.<name>] describes, from what the roster's live agents
cost now: one sample each, so it says it is thin, and it exits 1 when a role has
no sample. Exits 1 when something could not be read, and 4 when an access a
start needs is missing.

  skein {doctor}
  skein {doctor} --json
  skein {doctor} --edges
  skein {doctor} --capacity mini`),
		Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			o.File = file(c)
			if capacity != "" {
				return withDirs(func(d paths.Dirs) int { return cmd.CapacityPlan(d, o.File, capacity, o.JSON) })
			}
			if edges {
				return exitErr(cmd.DoctorEdges(cmd.DoctorEdgesOptions{JSON: o.JSON, File: o.File}))
			}
			return exitErr(cmd.Doctor(o))
		},
	}
	ownJSON(c, &o.JSON)
	c.Flags().StringVar(&capacity, "capacity", "", "Say how many agents fit on this machine.toml profile instead")
	c.Flags().BoolVar(&edges, "edges", false, "List every linked adapter, whether the roster names it, and its outside calls from the record")
	c.MarkFlagsMutuallyExclusive("edges", "capacity")
	return c
}

func checkCmd() *cobra.Command {
	var o cmd.CheckOptions
	c := &cobra.Command{
		Use:        names.Last(names.Check) + " [fleet]",
		SuggestFor: []string{"roster"}, // the scaffold's name for it
		Short:      "Check skein.toml for mistakes; changes nothing",
		Long: names.Expand(`Reads skein.toml, machine.toml, kinds/ and agents/, and checks every key and
the tree: every reports_to is an agent or the operator, there are no loops, and
a team has a lead only when it runs two or more agents. Every problem is
listed, with its line, and ends failed (exit 1). A crowded file, more than 40 lines of
keys, is a warning that names where each value belongs. In skein.toml only
[defaults] counts: the roster, its teams, phases, gate and runs live nowhere
else. An agent's settings go in agents/<name>.toml and a kind's in
kinds/<kind>.toml; an [[agent]] block holding one, or a [[kind]] block, is
refused, naming the file.

It also reads the cards, skills and allow and deny rules for a name 0.6
retired, and says each with its file, line and today's name (exit 1). A deny
rule on an old name holds today's name too, and check says what to write.

  skein {check}
  skein {check} --file ../fleet/skein.toml`),
		Args: fleetAfter,
		RunE: func(c *cobra.Command, _ []string) error {
			o.File = file(c)
			return withDirs(func(d paths.Dirs) int { return cmd.CheckWith(c.Context(), d, o) })
		},
	}
	return c
}

// accountHelp is --account's help: a person's, for one command.
const accountHelp = "Run on this account, a label or auto, in place of the roster's pin (a person's flag, for this run only)"

// pastLimitHelp is --past-limit's help: a person's, for one command.
const pastLimitHelp = "Start though the account is at its limit reserve (a person's flag, for this run only)"

func startCmd() *cobra.Command {
	var o cmd.StartOptions
	c := acts(&cobra.Command{ //nolint:dupl // a command of several names, as another is: its words and flags are its own
		Use:   names.Last(names.Start) + " [<name>...]",
		Short: "Start agents; a paused one resumes",
		Long: names.Expand(`Starts the agent the roster declares under that name, through the fleet's
launcher, with Remote Control on unless the roster says otherwise. The Engine
looks after the fleet from then on. In a fleet it did not look after yet, the
other agents that don't run stay off until skein {up} starts them.

Several names start each one on its own, a lead before the agents under it: one
that is queued or refused does not hold the others, and the last line counts
them. --team does so for every agent the roster declares in that team. No agent
of the line is paused to free a place for another.

--dry-run for one agent says each guard's reading, in the order a start asks
them, then whether it would start, be queued or be refused.

  skein {start} builder
  skein {start} builder --dry-run
  skein {start} builder reviewer
  skein {start} --team core
  skein {start} --fleet acme -- builder`),
		Args: cobra.ArbitraryArgs,
		RunE: func(c *cobra.Command, a []string) error {
			o.File = file(c)
			o.Name, o.Names = oneOrSeveral(a)
			return exitErr(cmd.Start(o))
		},
	})
	c.Flags().BoolVar(&o.Fresh, "fresh", false, "Start a new session though its conversation could be resumed")
	c.Flags().BoolVar(&o.PastLimit, "past-limit", false, pastLimitHelp)
	c.Flags().StringVar(&o.Account, "account", "", accountHelp)
	c.Flags().StringVar(&o.Team, "team", "", "Every agent of this team, leads first")
	return c
}

// oneOrSeveral is the agents a names: the one, or all of several.
func oneOrSeveral(a []string) (one string, several []string) {
	if len(a) == 1 {
		return a[0], nil
	}
	return "", a
}

func runCmd() *cobra.Command {
	var o cmd.RunOptions
	c := acts(&cobra.Command{
		Use:   names.Last(names.Run) + " <kind> [task]",
		Short: "A one-task agent from a kind; it ends when done",
		Long: names.Expand(`Starts an instance of a kind in kinds/<kind>.toml, named <kind>-<4 hex>, told its task, to report
to its parent and then to stand down. It counts against the cap, its kind's
max and the parent's team. Refused at once when there is no room, or with
--wait queued until there is, and expired, exit 5, when the wait runs out.
With --wait, a start the Engine took and has not answered by the end of the wait
and 30s more ends not ready, exit 4.

  skein {run} scout "list every caller of parseRoster"
  skein {run} scout "list every caller of parseRoster" --wait 30m`),
		Args: cobra.RangeArgs(1, 2),
		RunE: func(c *cobra.Command, a []string) error {
			o.File, o.Kind = file(c), a[0]
			if len(a) > 1 {
				o.Task = a[1]
			}
			return exitErr(cmd.Run(c.Context(), o))
		},
	})
	c.Flags().DurationVar(&o.Wait, "wait", 0, "Queue it for up to this long when there is no room (default: refuse at once)")
	c.Flags().BoolVar(&o.PastLimit, "past-limit", false, pastLimitHelp)
	c.Flags().StringVar(&o.Account, "account", "", accountHelp)
	return c
}

func stopCmd() *cobra.Command {
	var o cmd.StopOptions
	c := acts(&cobra.Command{ //nolint:dupl // a command of several names, as another is: its words and flags are its own
		Use:   names.Last(names.Stop) + " [<name>...]",
		Short: "Close agents once their work is saved and pushed",
		Long: names.Expand(`Asks the session to stand down through its runtime, waits until it is settled,
then checks its worktree. A dirty tree or unpushed commits are refused, with
what the check answered and the line that pauses it with its work as it is, and
the agent is left running (R3). Only a clean, pushed,
settled session is closed through its launcher, and its scratch and tmp
untouched for [disk] scratch_days goes as {prune} takes it. Nothing is typed into it, and
it is never killed. A session that runs where no launcher of skein's holds it
(imported, started by hand, in Superset or with claude --bg) is refused, exit
5: end it where it was started.

Several names stand each one down on its own: one that is refused does not hold
the others, and the summary says which stopped.

--wait bounds the whole command, its hand-off to the Engine too: where the
Engine took the stop and has not said it is done by the end of the wait and 30s
more, the command ends not ready, exit 4, with the line that asks again.

--team asks every running agent of one team at once, then closes each as {stop}
NAME does, the agents that report to a lead before the lead. It ends on one
summary: who stood down clean, who was refused and what each left unsaved, who
was not running. Exit 5 when any was refused. {down} stands the whole fleet down.

Before it asks, it marks each agent it names stopped (a row of the
fleet's database): the plan leaves a marked agent, so no round of the Engine's
starts it again. The next {up} clears every mark, and
{start} NAME clears its one.

  skein {stop} builder --dry-run
  skein {stop} builder
  skein {stop} builder tester
  skein {stop} --fleet acme -- builder
  skein {stop} --team core --wait 20m`),
		Args: cobra.ArbitraryArgs,
		RunE: func(c *cobra.Command, a []string) error {
			o.File = file(c)
			o.Name, o.Names = oneOrSeveral(a)
			return exitErr(cmd.Stop(o))
		},
	})
	c.Flags().DurationVar(&o.Wait, "wait", cmd.DefaultStopWait, "How long to wait for it to save its work and settle")
	c.Flags().StringVar(&o.Team, "team", "", "Every running agent of this team, leaves first")
	return c
}

func parkCmd() *cobra.Command {
	var o cmd.ParkOptions
	c := acts(&cobra.Command{
		Use:   names.Last(names.Park) + " [<name>...]",
		Short: "Close idle agents, keeping their conversations to resume",
		Long: names.Expand(`Puts an agent away in seconds, where {stop} takes minutes. An agent idle at
its prompt is closed through its launcher with no stand-down: no NOW line, no
commit, no push, so none of the repo's gates run. Its worktree is left exactly
as it is, and its conversation is kept. Its place under the cap and its memory are free.

A paused agent stays paused: {up} leaves it. {start} NAME resumes
its conversation, and so does a note sent to it ({send}). A session that is
working, mid tool call, waiting on a person, or whose state could not be read
is refused, exit 5, and left running. {stop} is still the way to put away an
agent whose ticket is done.

Several names pause each one on its own, an agent before its lead: one that is
refused does not hold the others, and the last line counts them. --team does so
for every running agent of that team. --wait is then each agent's own.

On a loaded machine a pause can take longer than its 20s: --wait bounds the whole
command, as {stop}'s does, for the fleet's turn, for reading what runs and for the
Engine's answer. Where the Engine took the pause and has not answered by then, it
says so, and the fleet's loop goes on and pauses the agent once it is idle at its prompt.

  skein {park} builder-2 --dry-run
  skein {park} builder-2
  skein {park} builder-2 --wait 3m
  skein {park} builder-1 builder-2
  skein {park} --team core
  skein {park} --fleet acme -- builder-2`),
		Args: cobra.ArbitraryArgs,
		RunE: func(c *cobra.Command, a []string) error {
			o.File = file(c)
			o.Name, o.Names = oneOrSeveral(a)
			return exitErr(cmd.Park(c.Context(), o))
		},
	})
	c.Flags().DurationVar(&o.Wait, "wait", 0, "How long to wait for the fleet's turn, for what runs to be read and for the Engine's answer (default 20s)")
	c.Flags().StringVar(&o.Team, "team", "", "Every running agent of this team, leaves first")
	return c
}

func logCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   names.Log,
		Short: "Write to your team's run log",
		Long: names.Expand(`Writes to your team's run log, through the fleet's loop in the Engine.

  skein {log} now "<what you are doing>"`),
		Args: cobra.NoArgs,
	}
	var lineFile string
	now := acts(&cobra.Command{
		Use:   names.Now + " <text>",
		Short: "Write your NOW line in your team's run log",
		Long: names.Expand(`Writes one line, NOW (<you>): <HH:MM>Z <text>, as the last line of today's
log in your team's run log, on its repo's default branch. You run no git and
need no push right: the fleet's loop in the Engine writes it as you,
through the forge, in the order the lines were asked for. A line that meets
the log moved by another is read and written again, [runlog] push_retries
times (2 unless skein.toml says); past that it says so and exits 1, and so
does a forge or a branch rule that refuses the write, naming it. A line no
loop takes is held on this machine: it says so and why, exits 0, and the
fleet's loop writes it once it runs, so don't send it again.

With --dry-run it says the line and the file and writes nothing.

A line that holds what looks like a secret is refused. --body-file (- for
stdin) takes the line from a file, for words about a command: a harness's
deny rule reads the command line, and a line that only names a forbidden
command is refused there. It runs nothing and is no way to run one. The
line's text is then not said back, and the same limits hold.

  skein {log} now "picked up the stand-down fix; PR next"
  skein {log} now "proved tree 3f2a9c1"
  skein {log} now --body-file line.txt`),
		Args: func(c *cobra.Command, a []string) error {
			if lineFile != "" {
				return cobra.NoArgs(c, a)
			}
			return cobra.MinimumNArgs(1)(c, a)
		},
		RunE: func(c *cobra.Command, a []string) error {
			return exitErr(cmd.LogNow(c.Context(), cmd.LogNowOptions{File: file(c), Text: strings.Join(a, " "), BodyFile: lineFile}))
		},
	})
	now.Flags().StringVar(&lineFile, "body-file", "", "The line from this file, - for stdin, so its words are not in the command")
	c.AddCommand(now)
	return c
}

func warmCmd() *cobra.Command {
	var again, old bool
	c := acts(&cobra.Command{
		Use:    names.Warm,
		Hidden: true, // an agent runs it where a repo's setup is due, never a person
		Short:  "Run this worktree's setup step where it is due",
		Long: names.Expand(`A repo's setup step (skein.toml, [repos."owner/name".setup]) is a
command run in a worktree under a job: in a worktree it has never run in,
and, where it says so, when files it names change. {warm} reads whether it is
due here and why, runs it and records the run; with --dry-run it only says so.

  skein {warm} --dry-run
  skein {warm}
  skein {warm} --again`),
		Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			if c.Flags().Changed(strings.TrimPrefix(retired.Apply, "--")) && (!old || !again || is(c, flagDryRun)) {
				return applyGone(c)
			}
			f := file(c)
			return withDirs(func(d paths.Dirs) int { return cmd.Warm(c.Context(), d, f, again) })
		},
	})
	c.Flags().BoolVar(&again, "again", false, "Run the step whether it is due or not")
	// A 0.6 Engine still up as skein is replaced runs warm --apply --again beside a session it starts, its
	// mark that the step runs already made. Refused, the mark stays and the agent waits on a step nobody runs.
	oldFlag := strings.TrimPrefix(retired.Apply, "--")
	c.Flags().BoolVar(&old, oldFlag, false, "Taken with --again alone, as a 0.6 Engine types it")
	_ = c.Flags().MarkHidden(oldFlag) //nolint:errcheck // it is defined on the line above
	return c
}

func jobCmd() *cobra.Command {
	var asJSON, shell, again, detach bool
	var runID string
	c := &cobra.Command{
		Use:   names.Job + " [<name> -- <command>…]",
		Short: "Run a heavy command in one of the machine's job slots",
		Long: names.Expand(`machine.toml's [jobs.<name>] names how many of a heavy job run at once across
every fleet, and the commands that need a slot. skein {job} <name> -- <command>
waits for a slot, in turn, runs the command holding it, and exits with its
status. While the disk is below [disk] available it waits first, saying
"disk below floor", the Engine's next round prunes the agents' folders for it,
and the agent's lead is told once. The turn is the machine's, the same from every fleet: the job's
first (first = ["e2e"] unless it names its own) from any fleet, then
whoever asked first across every fleet; skein {job} prints each job's
rule and why each waiter is where it is. A crash frees the slot. With no
name it lists each job's slots and who waits, each agent as fleet/agent
with its lead and the roster that names it, read from the machine's
registry, since a holder may be another fleet's. skein's plugin denies a bare
command a job needs, in the session, and names this wrapper to run instead.

The command runs in its own process group, and the slot is held until every
process of it has exited. An interrupt or a terminate reaches the group
through skein. The group is not the terminal's, so a command that reads the
terminal (a prompt, a test runner's watch mode) stops: a job is a command
that runs unattended.

The command's program runs itself, so a shell function or alias of the
caller's (a wrapper that sets a registry's token for one program alone) does not.
--shell, or shell = true on the job in machine.toml, runs it through the
caller's $SHELL, interactive: its startup files run first, then the
command, with the caller's PATH. Their functions apply and their aliases do
not, so write an alias the command needs as a function. Each run pays the
shell's start.
A command a job's [jobs.<name>.proves] names for a tier proves that tier of
the tree it runs on, where its worktree is clean: a run that exits 0 and
leaves the tree as it found it is kept as the proof (skein {proven} --tier).
A second run of the same command on a proven tree is not made: skein {job}
says when and by whom it was proven and exits 0. --again runs it anyway.

A run that may outlast the call that starts it, as a gate longer than a tool's
own time limit does, takes --detach: it runs in a session of its own, waits
for its slot and holds it there, and its id is printed at once. skein {job}
wait <id> reads how it ended from any later call. On Windows a program of such
a run may leave it by asking to, as a session host does, and then runs on after
the run's end or its stop: end it by its own stop.

  skein {job}
  skein {job} heavy-test -- ./run-tests
  skein {job} build --shell -- ./install-deps
  skein {job} heavy-test --detach -- ./run-tests
  skein {job} wait <id> [--timeout 9m]
  skein {job} stop [<name>]
  skein {job} history [--since 24h] [--agent builder-2] [--json]`),
		Args: cobra.ArbitraryArgs,
		RunE: func(c *cobra.Command, a []string) error {
			o := cmd.JobOptions{JSON: asJSON, Shell: shell, Again: again, Detach: detach, RunID: runID}
			dash := c.ArgsLenAtDash()
			switch {
			case len(a) == 0:
			case dash == 1:
				o.Name, o.Argv = a[0], a[1:]
			case dash < 0 && len(a) == 1:
				o.Name = a[0]
			default:
				return errors.New("give the job's name, then -- and the command: skein job heavy-test -- ./run-tests")
			}
			if shell && o.Name == "" {
				return errors.New("--shell runs a command: skein job build --shell -- ./install-deps")
			}
			if detach && o.Name == "" {
				return errors.New("--detach runs a command: skein job heavy-test --detach -- ./run-tests")
			}
			return withDirs(func(d paths.Dirs) int { return cmd.Job(d, o) })
		},
	}
	ownJSON(c, &asJSON)
	c.Flags().BoolVar(&shell, "shell", false, "Run the command through the caller's $SHELL, interactive, so its startup files' functions apply (aliases do not)")
	c.Flags().BoolVar(&again, "again", false, "Run a command that proves a tier even on a tree the job history holds its proof of")
	c.Flags().BoolVar(&detach, "detach", false, "Start the run in a session of its own and print its id, which skein job wait reads")
	c.Flags().StringVar(&runID, cmd.RunIDFlag, "", "The detached run this process is; --detach gives it")
	_ = c.Flags().MarkHidden(cmd.RunIDFlag) //nolint:errcheck // it fails only for a flag that is not there
	c.AddCommand(jobStopCmd(), jobHistoryCmd(), jobWaitCmd())
	return c
}

// jobWaitCmd is skein job wait: how a detached run ended.
func jobWaitCmd() *cobra.Command {
	var o cmd.JobWaitOptions
	c := &cobra.Command{
		Use:   "wait <id>",
		Short: "Wait for a detached run, print its log, exit with its status",
		Long: names.Expand(`Waits for the run whose id skein {job} <name> --detach printed, then prints how
it ended, where its log is and the log's last lines, and exits with the
command's own status. A run that ended before is read at once: its exit and
its log are kept for a week.

--timeout bounds the wait, for a caller with a time limit of its own. A run
still going then is said to be, and the wait exits busy (3): ask again with
the same id, the run goes on. A run whose process is gone and kept no exit,
as after a restart of the machine, has no verdict: it says so and exits 1.
--json gives the state, running, ended or lost, beside the command's exit,
which may be 1 or 3 too.

  skein {job} wait 20261212T193000Z-1a2b3c4d
  skein {job} wait 20261212T193000Z-1a2b3c4d --timeout 9m`),
		Args: cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, a []string) error {
			o.ID = a[0]
			return withDirs(func(d paths.Dirs) int { return cmd.JobWait(c.Context(), d, o) })
		},
	}
	c.Flags().DurationVar(&o.Timeout, "timeout", 0, "Wait no longer than this, such as 9m; 0 waits for as long as the run takes")
	ownJSON(c, &o.JSON)
	return c
}

// jobHistoryCmd is skein job history: the machine's job runs as the Engine
// keeps them.
func jobHistoryCmd() *cobra.Command {
	var o cmd.JobHistoryOptions
	c := &cobra.Command{
		Use:   names.JobRuns,
		Short: "List this machine's heavy-job runs, with exit and load",
		Long: names.Expand(`Each run of skein {job} <name> -- <command> is kept by the Engine, in the
machine's database: when it was queued, when it took its slot and which,
when it ended and its exit status, who ran it, the command, masked, and the
machine's one-minute load and memory pressure at its start and end. A run
with no end still runs, or its holder died first. Runs are kept for
[engine] job_history_days in machine.toml, 90 days unless set. --json gives
each run with waited_s and ran_s.

  skein {job} history
  skein {job} history --since 24h --agent builder-2
  skein {job} history --json`),
		Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			return withDirs(func(d paths.Dirs) int { return cmd.JobHistory(c.Context(), d, o) })
		},
	}
	c.Flags().StringVar(&o.Since, "since", "", "Only the runs started since then: 18:00, 24h, or a date and time (default: every run kept)")
	c.Flags().StringVar(&o.Agent, "agent", "", "Only this agent's runs")
	ownJSON(c, &o.JSON)
	return c
}

// jobStopCmd is skein job stop: an agent ends its own run, and a
// person any run, the plan first.
func jobStopCmd() *cobra.Command {
	return acts(&cobra.Command{
		Use:   names.JobStop + " [<name>]",
		Short: "Stop a heavy job's run: an agent its own, a person any",
		Long: names.Expand(`Stops the runs of the job, or of every job with no name, and says which: from
an agent's session that agent's own, another's refused, naming whose it is,
and from a terminal whoever's they are. --dry-run lists what it would stop.
A run is found by the slot it holds
and ended by the process tree skein job made for it, never by a pid or a
pattern. On Windows a program that left a detached run is not in that tree once
the one that started it has exited: it runs on until its own stop.
A job is not a session: a session id is refused.

  skein {job} stop
  skein {job} stop heavy-test --dry-run
  skein {job} stop heavy-test`),
		Args: cobra.MaximumNArgs(1),
		RunE: func(_ *cobra.Command, a []string) error {
			name := ""
			if len(a) == 1 {
				name = a[0]
			}
			return withDirs(func(d paths.Dirs) int { return cmd.JobStop(d, name, !cmd.Console().DryRun()) })
		},
	})
}

func openCmd() *cobra.Command {
	return &cobra.Command{
		Use:   names.Last(names.Open) + " <name>",
		Short: "Go into an agent's session, where you can talk to it",
		Long: names.Expand(`Takes you into the agent's own terminal, through the launcher that holds its
session. In tmux it says first which keys bring you back, and the agent runs on
when you leave. Superset shows the session in its own window.

With no terminal, with --no-input or --dry-run, or in an agent's session it runs
nothing and prints the command that opens the session, to paste into a terminal.
It does so too for a session its launcher can't take you into, a background one
among them.

  skein {open} builder-2`),
		Args: cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			return exitErr(cmd.Open(c.Context(), cmd.OpenOptions{File: file(c), Agent: args[0]}))
		},
	}
}

func sendCmd() *cobra.Command {
	var body, ticket, withdraw, decides, opinion string
	var held bool
	c := acts(&cobra.Command{
		Use:   names.Last(names.Send) + " <name>... [<text>]",
		Short: "A note agents read when next idle; wakes a paused one",
		Long: names.Expand(`Posts the note to the agent's inbox, from whoever runs it, and delivers it:
through the hook of an agent that runs, or as the first
prompt of one started or resumed for it, inside the checks on a start. A session
that is not running cannot be sent a message any other way. A stop holds an
agent down: the note waits until it starts. A round of the
Engine's wakes an on-demand agent for a note too.

send ends once the note is stored: it says the note is posted, exits 0 and waits
for no round. The fleet's next round starts a stopped or paused agent with it, so
no second command is needed. An agent whose hook does not take a note, idle at
its prompt, is paused, and the next round resumes it with the note. Where the
note can't be read yet, send says why. Where the Engine runs no loop for the
fleet, send wakes the agent itself. --held waits for the fleet's turn no longer
than the roster's [send] wait (30s unless it says, at most 45s).

An agent of another fleet on this machine, named <fleet>/<name> or by
a name only another registered fleet declares, is refused, naming its
lead there and the lead to ask instead: a note across fleets is the
scope rule's, not send's.

A note holds 1000 bytes: it is a pointer, not a report. A longer text
goes in a file, sent with --body-file (- for stdin): skein keeps it beside
the agent's inbox and sends a note of its first line and where the rest is.

  skein {send} builder-2 "ticket 41 is yours: the PR, its test, then tell me"
  skein {send} builder-2 "ticket 41 is yours"
  skein {send} designer --body-file brief.md

Several names send the note to each on its own: one that is refused does not
hold the others, each has its line, and the exit is the first one's that got no
note, else 0. The last word is the
text, unless it is an agent of the roster: with names alone, the text is read
from stdin, which has 10s to end. --body-file - waits for as long as it takes.
With --body-file or --held every word is a name, and a last one that is no agent
of the roster is refused, with nothing sent.

  skein {send} builder-2 designer "the freeze is at noon"
  git log -1 | skein {send} builder-2 designer

A note about a ticket (its url in the text, or --ticket) is dropped, unread and
with its sender told, once that ticket closes or moves to another milestone, and
one held past the roster's held_note_ttl (12h unless it says) is dropped too. A
newer note from the same sender about the same ticket replaces a held one.

--held posts nothing. With --dry-run it lists every note held for the agent,
each with its id, marks the ones you may take back, and says what delivering
them would do. Without, every note held for the agent is delivered, oldest first: an agent that
runs has its hook nudged, and one that does not is started, or resumed where it
has a conversation, with them as its first prompt, inside the checks on a start,
and queued when there is no room. An agent a stop closed is not woken: the notes wait
until {start} or {up}. --withdraw takes a held note back and wakes nobody:
your own, or one an agent sent to an agent under you. --withdraw all takes
every one you may. A note a person sent is a person's to take back.

  skein {send} builder-2 "ticket 41 is yours" --ticket owner/repo#41
  skein {send} builder-2 --held --dry-run
  skein {send} builder-2 --held
  skein {send} builder-2 designer --held
  skein {send} builder-2 --withdraw send-1a2b3c4d
  skein {send} builder-2 --withdraw all

While the phase is unattended, a question that climbs to a person goes to the
agent's lead instead, with the line that answers it: the answer is the note, and
--decides keeps it as the question's decision, which the morning report lists.

  skein {send} builder-2 "take the second" --decides "builder-2|ask|2026-12-08T03:00:00Z"`),
		Args: func(c *cobra.Command, a []string) error {
			if held && (body != "" || withdraw != "") {
				return errors.New("--held delivers the notes that wait and sends none of its own: leave the other flag out")
			}
			if withdraw != "" {
				return cobra.ExactArgs(1)(c, a)
			}
			return cobra.MinimumNArgs(1)(c, a)
		},
		RunE: func(c *cobra.Command, a []string) error {
			o := cmd.SendOptions{File: file(c), Words: a, BodyFile: body, Ticket: ticket, Withdraw: withdraw, Held: held, Decides: decides, Opinion: opinion}
			return exitErr(cmd.Send(o))
		},
	})
	c.Flags().StringVar(&body, "body-file", "", "Send a long note from this file, - for stdin: kept beside the inbox, with a pointer note sent")
	c.Flags().StringVar(&ticket, "ticket", "", "The ticket the note is about, its url or owner/repo#N: the note is dropped when it closes or moves (default: the first url in the text)")
	c.Flags().StringVar(&withdraw, "withdraw", "", "Take back the held note with this id, or all: those you sent, and those agents sent to one under you")
	c.Flags().BoolVar(&held, "held", false, "Deliver the notes held for the agent, waking it if it sleeps; with --dry-run, list them and mark the ones you may withdraw")
	c.Flags().StringVar(&decides, "decides", "", "The question the note answers, the key its note named: kept as that question's decision")
	c.Flags().StringVar(&opinion, "opinion", "", "With --decides, the agent whose opinion the answer took")
	return c
}

func assignCmd() *cobra.Command {
	return stub(acts(&cobra.Command{
		Use:    names.Assign + " <name> <ticket>",
		Hidden: true,
		Short:  "Record what an agent is assigned, in its team's run log",
		Long: names.Expand(`Written by a lead or the hub, with who gave it and when.

  skein {assign} builder-2 41`),
		Args: cobra.ExactArgs(2),
	}))
}

func reportCmd() *cobra.Command {
	var o cmd.ReportOptions
	c := &cobra.Command{
		Use:   names.Last(names.Report) + " [fleet]",
		Short: "Morning report: what needs you, what was proven, failures",
		Long: names.Expand(`What needs you leads, with about how many minutes it takes: agents waiting on
a person, stalled agents, failed proofs. Then what the e2e agents proved
overnight, read from the proven verdicts in the run logs and the messages,
then failures, stalls, guard refusals, restarts with their config
hashes, tokens and RAM per role, and queue waits. A source that could not be
read is listed as not read. It only reads.

  skein {report}
  skein {report} --since 22:00
  skein {report} --since 12h --json
  skein {report} --since 12h --check

--check judges the night instead of printing it: no agent stuck, no dialog
unanswered, no limit or stall unhandled, no note lost. It prints why and ends
0 for a clean night, 1 when something stands open, and 4 when a record could not
be read, which is never taken for clean.`),
		Args: fleetAfter,
		RunE: func(c *cobra.Command, _ []string) error {
			o.File = file(c)
			return withDirs(func(d paths.Dirs) int { return cmd.MorningReport(d, o) })
		},
	}
	c.Flags().StringVar(&o.Since, "since", "", "Where the report starts: 18:00, 12h, or a date and time (default when you last looked in the app, else 18:00)")
	ownJSON(c, &o.JSON)
	c.Flags().BoolVar(&o.Check, "check", false, "Judge the night: exit 0 clean, 1 something open, 4 something unread")
	return c
}

// forgeCmd is the forge program's shim: hidden, since a person
// never types it. A link named for the forge's program on an agent's PATH
// starts skein as it, and the binary turns that into skein forge -- <args>.
func forgeCmd() *cobra.Command {
	return &cobra.Command{
		Use:                names.Forge + " -- <args>…",
		Short:              "Run the forge's program for an agent, counting the call",
		Hidden:             true,
		DisableFlagParsing: true,
		RunE: func(_ *cobra.Command, args []string) error {
			if len(args) > 0 && args[0] == "--" {
				args = args[1:]
			}
			return exitErr(cmd.Forge(cmd.ForgeOptions{Args: args})) // its folders unread, the call still runs (R9)
		},
	}
}

// ciCmd is what an agent asks of a repo's CI: hidden, since a person has the
// forge's own page.
func ciCmd() *cobra.Command {
	var o cmd.CIWaitOptions
	wait := &cobra.Command{
		Use:   names.Last(names.CIWait) + " <owner/repo> <run-id>…",
		Short: "Wait for CI runs, a line as each ends",
		Long: names.Expand(`Asks GitHub every 3 minutes how the runs stand, all of them in one call, and
prints a line as each ends. A list that has not changed costs nothing of the
hourly calls every fleet here shares, so use this and not gh run watch.

Exits 0 when every run ended green. A run that ended not green, skipped and
cancelled too, exits failed (1), even with others still running when time is
up. --timeout bounds the wait: runs still going then are said to be, with the
line that goes on waiting, and the wait exits busy (3). A run that can't be
read at all exits not ready (4).

Run it in the background: a wait can outlast one call of your shell.

  skein {ciwait} acme/shop 7012345678
  skein {ciwait} acme/shop 7012345678 7012345679 --timeout 1h`),
		Args: cobra.MinimumNArgs(2),
		RunE: func(c *cobra.Command, a []string) error {
			o.Repo, o.IDs = a[0], a[1:]
			return exitErr(cmd.CIWait(c.Context(), o))
		},
	}
	wait.Flags().DurationVar(&o.Timeout, "timeout", 40*time.Minute, "Wait no longer than this, such as 1h; the runs go on")
	c := &cobra.Command{Use: names.CI, Short: "What an agent asks of a repo's CI runs", Hidden: true}
	c.AddCommand(wait)
	return c
}

// confineCmd is the step skein job starts a command through: hidden, since
// skein writes its line and a person never does.
func confineCmd() *cobra.Command {
	return &cobra.Command{
		Use:                names.Confine + " <report> <program> [args…]",
		Short:              "Run a job's program so that it signals only its own processes",
		Hidden:             true,
		DisableFlagParsing: true,
		Args:               cobra.MinimumNArgs(2),
		RunE:               func(_ *cobra.Command, a []string) error { return exitErr(cmd.Confine(a[0], a[1], a[2:])) },
	}
}

// newBackup is backup, and where its --json is kept, for data backup's.
func newBackup() (*cobra.Command, *bool) {
	var o cmd.BackupOptions
	c := acts(&cobra.Command{
		Use:   names.Last(names.Backup),
		Short: "Back up the Engine's databases into a folder",
		Long: names.Expand(`The Engine writes its machine's database and each owned fleet's, one file
each, while agents run. The folder is --to, or [backup] to in machine.toml, and
the newest --keep of each database stay there ([backup] keep, 7 unless set).

  skein {backup} --to ~/backups --dry-run
  skein {backup} --to ~/backups`),
		Args: cobra.NoArgs,
		RunE: func(run *cobra.Command, _ []string) error {
			return withDirs(func(d paths.Dirs) int { return cmd.Backup(run.Context(), d, o) })
		},
	})
	c.Flags().StringVar(&o.To, "to", "", "The folder to write them into")
	c.Flags().IntVar(&o.Keep, "keep", 0, "How many backups of each database to keep")
	return c, &o.JSON
}

// runWithDirs is the run of a command that takes the roster's file from its flags,
// then runs against skein's folders: restore, verify and data share it.
func runWithDirs(set func(*cobra.Command), do func(*cobra.Command, paths.Dirs) int) func(*cobra.Command, []string) error {
	return func(c *cobra.Command, _ []string) error {
		set(c)
		return withDirs(func(d paths.Dirs) int { return do(c, d) })
	}
}

// engineVerb is one of a person's `skein engine` commands that acts on the
// Engine's program.
func engineVerb(path, short string, run func(context.Context, paths.Dirs) int) *cobra.Command {
	return acts(&cobra.Command{
		Use:   names.Last(path),
		Short: short,
		Args:  cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			return withDirs(func(d paths.Dirs) int { return run(c.Context(), d) })
		},
	})
}

// stopEngine is engine stop as the binary runs it.
var stopEngine = cmd.EngineStop //nolint:gochecknoglobals // a seam the tests set

// engineCmd is the Engine, one per user on the machine; a person needs it
// where the Engine is down, to start or restart it, and to read its log.
func engineCmd() *cobra.Command {
	var asJSON bool
	look := func(run *cobra.Command, _ []string) error {
		return withDirs(func(d paths.Dirs) int { return cmd.EngineLookRun(run.Context(), d, asJSON) })
	}
	c := &cobra.Command{
		Use:   names.Engine,
		Short: "skein's background service; runs while your agents do",
		Args:  cobra.NoArgs,
		RunE:  look,
	}
	ownJSON(c, &asJSON)
	status := &cobra.Command{
		Use:   names.Last(names.EngineStatus),
		Short: "Is it on, since when, and why",
		Args:  cobra.NoArgs,
		RunE:  look,
	}
	ownJSON(status, &asJSON)
	c.AddCommand(status)
	enable := engineVerb(names.EngineEnable, "Start the Engine at login; changes nothing now", cmd.EngineEnable)
	c.AddCommand(enable)
	disable := engineVerb(names.EngineDisable, "Do not start the Engine at login; changes nothing now", cmd.EngineDisable)
	c.AddCommand(disable)
	c.AddCommand(engineVerb(names.EngineStart, "Start the Engine, and list the fleets it resumes", cmd.EngineStart))
	var o cmd.EngineStopOptions
	stop := engineVerb(names.EngineStop, "Stop the Engine until started; refused while agents run", func(ctx context.Context, d paths.Dirs) int { return stopEngine(ctx, d, o) })
	stop.Flags().BoolVar(&o.Park, "pause-first", false, "Pause each agent idle at its prompt before the Engine stops; one that can't be paused stops nothing")
	stop.Flags().BoolVar(&o.WithAgents, "with-agents", false, "Stand every running agent down first, after the word stop is typed")
	stop.PreRunE = func(c *cobra.Command, _ []string) error { o.Yes = is(c, flagYes); return nil }
	c.AddCommand(stop)
	c.AddCommand(engineVerb(names.EngineRestart, "Restart the Engine; never touches agents", cmd.EngineRestart))
	c.AddCommand(engineVerb(names.EngineProfile, "Write the Engine's CPU and memory use over 30 s to files", cmd.EngineProfile))
	var follow bool
	logs := &cobra.Command{
		Use:     names.Last(names.EngineLogs),
		Aliases: []string{names.EngineLog},
		Short:   "The Engine's log (-f follows)",
		Args:    cobra.NoArgs,
		RunE: func(run *cobra.Command, _ []string) error {
			return withDirs(func(d paths.Dirs) int { return cmd.EngineLog(run.Context(), d, follow) })
		},
	}
	logs.Flags().BoolVarP(&follow, "follow", "f", false, "Print each new line until interrupted")
	c.AddCommand(logs)
	c.Long = names.Expand(`The Engine runs every fleet handed to it, a loop each. With
no command, or status, this prints its state, since when it runs, what it keeps of
each fleet and whether it starts at login, and these start, stop and restart it by
hand, and read its log.

  skein {engine}
  skein {engine} start
  skein {engine} logs -f`)
	for _, sub := range c.Commands() {
		if sub.Long == "" {
			sub.Long = sub.Short + "."
		}
		sub.Long += "\n\n  " + names.Tool + " " + names.Engine + " " + sub.Name()
	}
	return c
}

func provenCmd() *cobra.Command {
	var o cmd.ProvenOptions
	var tier string
	c := &cobra.Command{
		Use:   names.Proven + " <tree>",
		Short: "Whether the run logs hold a proof of a tree, so its push can skip the full check",
		Long: names.Expand(`Reads the run logs for a proven verdict from an agent of kind e2e that names
the tree ("tree <hash>") and says the full verify ran on it, with no later failed
verdict for the same tree. It matches the tree, not a commit, so a merge that rewraps
a proven tree counts. The pre-push hook asks it before the full check and skips the
check on a yes.
Exits 0 for a proof, and 1 for none or when the run logs could not be read. It only reads.

  skein {proven} $(git rev-parse HEAD^{tree})

With --hosted it asks the forge instead: whether the repo origin names holds a green run of its
test workflow, from a drain's pull request or the merge queue, that uploaded the tree's
proved-tree artifact. The tree is then the full forty characters. A tag's push asks it, since
the hosted proof is the tag's proof. No roster is read, and a forge that cannot be read is no proof.

  skein {proven} --hosted $(git rev-parse HEAD^{tree})

With --tier it reads this machine's job history instead: whether a run of a command that
machine.toml's [jobs.<name>.proves] names for the tier exited 0 on the tree, in a clean
worktree that the run left as it found it, in the last three days. No roster is read, and a
job history that cannot be read is no proof.

  skein {proven} --tier stop $(git rev-parse HEAD^{tree})`),
		Args: cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			o.File = file(c)
			o.Tree = args[0]
			if tier != "" {
				return withDirs(func(d paths.Dirs) int { return cmd.ProvenTier(d, o.Tree, tier) })
			}
			return withDirs(func(d paths.Dirs) int { return cmd.Proven(d, o) })
		},
	}
	c.Flags().BoolVar(&o.Hosted, "hosted", false, "read the forge's hosted proof of the tree, in the repo this clone's origin names")
	c.Flags().StringVar(&tier, "tier", "", "read this machine's job history for a green run that proves the tier on the tree")
	c.MarkFlagsMutuallyExclusive("hosted", "tier")
	return c
}

// usageCmd asks app/usage through cmd.Usage.
func usageCmd() *cobra.Command {
	var o cmd.UsageOptions
	c := &cobra.Command{
		Use:   names.Last(names.Usage) + " [fleet]",
		Short: "Tokens per agent, today and this week",
		Long: names.Expand(`Reads skein-engine's rows: each agent's tokens (input, output and cache
writes; cache reads left out) over [budgets]' day_window and week_window, the
last 24 hours and 7 days where unset, its account, and its ceiling, per_run,
none where no file sets it. A day past warn_at of the ceiling (80% where
unset) is warn, and past it is past: a budget warns and never stops an agent.
Then the week's tokens by the kind of action that spent them, and the share of
input the cache served, by model. Tokens skein-engine could not give are
unread, never 0. skein {doctor} --capacity takes one sample of each live
agent's memory and CPU.

  skein {usage}
  skein {usage} --json`),
		Args: fleetAfter,
		RunE: func(c *cobra.Command, _ []string) error {
			o.File = file(c)
			return withDirs(func(d paths.Dirs) int { return cmd.Usage(c.Context(), d, o) })
		},
	}
	ownJSON(c, &o.JSON)
	return c
}

func versionCmd(version, commit string) *cobra.Command {
	var asJSON bool
	c := &cobra.Command{
		Use:   names.Version,
		Short: "Report this build",
		Long: names.Expand(`Which skein this is: its version and the commit it was built from.

  skein {version}
  skein {version} --json`),
		Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error { return exitErr(cmd.Version(version, commit, asJSON)) },
	}
	ownJSON(c, &asJSON)
	return c
}

// hookCmd is the entrypoint a runtime runs for each event:
// skein hook <runtime> <event>, always exit 0 where it only records.
func hookCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   names.Hook + " <runtime> <event> [guard]",
		Short: "The hook a runtime runs for each event",
		Long: names.Expand(`Run by the agent runtime, never typed: skein passes it to every session it
starts, for that launch only. A hook that only records exits 0 whatever went
wrong (R9).

  skein {hook} claude SessionStart`),
		Args: cobra.RangeArgs(2, 3),
		RunE: func(_ *cobra.Command, a []string) error {
			guard := ""
			if len(a) == 3 {
				guard = a[2]
			}
			return exitErr(cmd.Hook(a[0], a[1], guard))
		},
	}
	c.AddCommand(&cobra.Command{
		Use:   hook.Runtime + " <event> [guard]",
		Short: "What Claude Code runs for one event: records it, briefs the session, or guards a tool",
		Long: names.Expand(`Claude Code runs it from skein's plugin, with the event's JSON on stdin; a
person never needs to. The recording entry exits 0 whatever went wrong, and
prints nothing on a payload it cannot read (R9). A guard names itself after the
event, and a closed guard (the push gate) denies what it could not read, as one
JSON line on stdout.

  skein {hook} claude SessionStart < payload.json
  skein {hook} claude PreToolUse gate < payload.json`),
		Args: cobra.RangeArgs(1, 2),
		RunE: func(_ *cobra.Command, a []string) error {
			guard := ""
			if len(a) == 2 {
				guard = a[1]
			}
			return exitErr(cmd.Hook(hook.Runtime, a[0], guard))
		},
	})
	return c
}

// initAsker is what init's wizard asks through: the session. A test swaps it
// for one that backs out at a question, which lines can't.
var initAsker = func() cmd.InitAsker { return cmd.Console() } //nolint:gochecknoglobals // a test's seam
