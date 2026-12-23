package root

// skein's commands, each named from package names.

import (
	"context"
	"errors"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/birdtable/skein/internal/app/usage"
	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/hook"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// addCommands is a function so the tests can build the real tree.
func addCommands(root *cobra.Command, version, commit string) {
	for _, c := range []*cobra.Command{initCmd(), addCmd(), teamCmd(), adoptCmd(), removeCmd(), renameCmd(), checkCmd(), statusCmd(), reportCmd(), planCmd(), upCmd(), downCmd(), startCmd(), stopCmd(), parkCmd(), runCmd(), sendCmd(), tuiCmd()} {
		c.GroupID = groupMain
		root.AddCommand(c)
	}
	for _, c := range []*cobra.Command{configCmd(), setupCmd(), jobCmd(), warmCmd(), pruneCmd(), provenCmd(), logCmd(), verifyCmd(), openCmd(), releaseCmd(), assignCmd(), usageCmd(), projectsCmd(), doctorCmd(), hookCmd(), versionCmd(version, commit)} {
		c.GroupID = groupMore
		root.AddCommand(c)
	}
	for _, c := range []*cobra.Command{engineCmd(), dataCmd(), exportCmd(), backupCmd(), restoreCmd()} {
		c.GroupID = groupMore
		root.AddCommand(c)
	}
	root.AddCommand(confineCmd()) // hidden: skein job's own step
	root.AddCommand(forgeCmd())   // hidden: an agent's own forge command, in no group of help's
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

func initCmd() *cobra.Command {
	var o cmd.InitOptions
	c := withApply(&cobra.Command{
		Use:   names.Init,
		Short: "Write a starter skein.toml and run log for a simple project",
		Long: names.Expand(`Writes skein.toml with one builder, launcher tmux and cap 1, and the first run
log, docs/runs/<date>.md. Refuses if skein.toml is there already. At a
terminal it asks for the project, the repo and the team that no flag gave.

  skein {init}
  skein {init} --project tidy --repo me/tidy --apply`),
		Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			if cmd.Console().DryRun() && cmd.CanAsk() {
				set, ok := cmd.AskInit(initAsker(), o, c.Flags().Changed)
				if !ok {
					return nil
				}
				if !answer(c, set) {
					return exitErr(ending.Code(ending.Usage))
				}
			}
			return exitErr(cmd.Init(o))
		},
	}, "Write them (default: say what would be written)")
	c.Flags().StringVar(&o.Project, "project", "", "The project's name (default: this folder's)")
	c.Flags().StringVar(&o.Repo, "repo", "", "The owner/name the builder works in (default: me/<project>)")
	c.Flags().StringVar(&o.Pin, "pin", cmd.InitPin, "The skein version the project pins")
	c.Flags().IntVar(&o.Team, "team", 1, "How many agents: 1 is a builder; 3 a lead, a builder and e2e")
	return c
}

func addCmd() *cobra.Command {
	var o cmd.AddOptions
	c := withApply(&cobra.Command{
		Use:   names.Add + " <name> --kind <kind>",
		Short: "Add an agent to the roster: one line in skein.toml, and its kind's file if it has none",
		Long: names.Expand(`Adds a line under [agents] in skein.toml. A kind the project has no
kinds/<kind>.toml for gets one, from skein's starter of that name (builder,
e2e, lead, reviewer) or a blank template. It starts nothing: skein {start} or
skein {up} does.

  skein {add} e2e --kind e2e
  skein {add} builder-2 --kind builder --team core --apply`),
		Args: cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, a []string) error {
			o.File, o.Name = file(c), a[0]
			return withDirs(func(d paths.Dirs) int { return cmd.Add(d, o) })
		},
	}, "Write it (default: say what would be written)")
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

func teamCmd() *cobra.Command {
	var o cmd.TeamOptions
	c := withApply(&cobra.Command{
		Use:   names.Team + " <team>",
		Short: "Make the agents on no team a team, under a new lead",
		Long: names.Expand(`Promotes a small project: writes [teams.<team>] in skein.toml, adds a lead of
skein's starter kind lead, and puts every agent on no team on the team, under
the lead. Each keeps its name, its worktree and its session, and its config
hash: team and reports_to are not in it, so the move restarts nothing. A new --cap changes
every agent's config, and --apply then restarts each running one, after its
stand-down, on the session it had. skein {add} --team grows the team after.

  skein {team} core
  skein {team} core --lead shop-lead --cap 3 --apply`),
		Args: cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, a []string) error {
			o.File, o.Team = file(c), a[0]
			return exitErr(cmd.Team(o))
		},
	}, "Write it (default: say what would be written)")
	c.Flags().StringVar(&o.Lead, "lead", "lead", "The new lead's name")
	c.Flags().Float64Var(&o.Share, "share", 1.0, "The team's share of the cap, above 0 and at most 1")
	c.Flags().IntVar(&o.Cap, "cap", 0, "The project's new cap (default: as it is)")
	return c
}

func adoptCmd() *cobra.Command {
	var o cmd.AdoptOptions
	c := withApply(&cobra.Command{
		Use:   names.Adopt + " <session-id|name> --as <agent>",
		Short: "Bring a Claude session skein did not start into the roster, its conversation kept",
		Long: names.Expand(`Finds the session in claude agents --json, in every config home, by its id,
its background id or its name. An interactive session that has exited, which
that list no longer holds, is found in the config homes' session records and
said to have exited. Adds the agent's line under [agents] and binds
it to the session, so its next start resumes the conversation. An agent the
roster has already keeps its line and is bound, unless a live session has it.
A session that works outside the project's home is refused, or adopted where
it is with --dir. The session goes on where it runs: skein
starts and closes nothing it did not start. With --closed the session has
ended: it is found by its full id in the transcripts of every config home
(projects/*/<id>.jsonl), refused if Claude's list names it, and the agent's
next start resumes that file by its path, from the agent's own folder.

  skein {adopt} poc --as builder
  skein {adopt} 6f1c2a9e-... --as web --kind builder --dir --apply`),
		Args: cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, a []string) error {
			o.File, o.Session = file(c), a[0]
			return exitErr(cmd.Adopt(o))
		},
	}, "Write it (default: say what would be written)")
	c.Flags().StringVar(&o.As, "as", "", "The agent it becomes")
	c.Flags().StringVar(&o.Kind, "kind", "", "Its kind: a kinds/<kind>.toml, or one of skein's starters (default: builder, or the kind its line has)")
	c.Flags().StringVar(&o.Repo, "repo", "", "The owner/name it works in (default: the first agent's)")
	c.Flags().StringVar(&o.Team, "team", "", "The team it joins (default: none)")
	c.Flags().StringVar(&o.ReportsTo, "reports-to", "", "Its parent (default: its team's lead, or the operator)")
	c.Flags().BoolVar(&o.Dir, "dir", false, "Adopt a session outside the project's home in its folder, as the agent's dir")
	c.Flags().BoolVar(&o.Closed, "closed", false, "The session has ended: find it by its transcript in the config homes, and resume it by that path wherever the agent's folder is")
	_ = c.MarkFlagRequired("as")
	return c
}

func removeCmd() *cobra.Command {
	return withApply(&cobra.Command{
		Use:   names.Remove + " <agent>",
		Short: "Take an agent out of the roster, after it stands down",
		Long: names.Expand(`Stands the agent down first if it runs, and refuses while it has work that is
not committed and pushed, saying what (R3). Then takes its line out of
skein.toml. A team left with fewer than two agents is a team no more: its
table goes, and the one who stays is solo. Its folder in skein's state (its
binding, scratch and inbox) goes as {prune} takes an orphan's, unless it holds
work no remote has. Its worktree and its agents/<name>.* stay where they are.

  skein {remove} e2e
  skein {remove} e2e --apply`),
		Args: cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, a []string) error {
			return exitErr(cmd.Remove(cmd.RemoveOptions{File: file(c), Name: a[0]}))
		},
	}, "Do it (default: say what would happen)")
}

func pruneCmd() *cobra.Command {
	var o cmd.PruneOptions
	var yes bool
	c := withApply(&cobra.Command{
		Use:   names.Prune,
		Short: "Delete the agents' old scratch and the folders no roster names",
		Long: names.Expand(`Lists what of the project's agents' folders in skein's state may go: an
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
	}, "Delete it, as --yes does")
	answers(c, &yes, &o.Preview, "Delete it without asking")
	return c
}

func renameCmd() *cobra.Command {
	return withApply(&cobra.Command{
		Use:   names.Rename + " <agent> <new-name>",
		Short: "Call an agent something else, after it stands down",
		Long: names.Expand(`Refuses while the agent runs or has work that is not committed and pushed
(R3). Then moves its skein.toml line, the reports_to and lead lines that name
it, its agents/<name>.* files, its state folder with its session, and its
worktree (git worktree move). Its branch stays, and so do the branches of its
open pull requests; new work is on skein/<new-name>.

  skein {rename} builder-2 fixer-1
  skein {rename} builder-2 fixer-1 --apply`),
		Args: cobra.ExactArgs(2),
		RunE: func(c *cobra.Command, a []string) error {
			return exitErr(cmd.Rename(cmd.RenameOptions{File: file(c), Old: a[0], New: a[1]}))
		},
	}, "Do it (default: say what would happen)")
}

func configCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   names.Config,
		Short: "An agent's effective config, each value with the file and line it came from",
		Long: names.Expand(`An agent's settings come from machine.toml, skein.toml's [defaults], its
kind's kinds/<kind>.toml and its own agents/<name>.toml, the most specific
winning and the strictest limit holding. It only reads.

  skein {config} show builder-2
  skein {config} diff builder-2`),
		Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error { return c.Help() },
	}
	var show, diff cmd.ConfigOptions
	s := &cobra.Command{
		Use:   names.Show + " <agent|kind>",
		Short: "The effective config, and where each value came from",
		Long: names.Expand(`Every value set for the agent, or for an instance of the kind, with the file
and line it came from, then the keys no level set, which Claude's own defaults
hold. The account row is always there: the pin, or auto, then the config home a
start runs in and its account now.

  skein {config} show builder-2
    account          auto → default (account-3)         cswap active
  skein {config} show reviewer --json`),
		Args: cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, a []string) error {
			show.File, show.Agent = file(c), a[0]
			d, _ := cmd.FoldersOrUnread() // unread, the roster's pin stands (R9): not withDirs
			return exitErr(cmd.ConfigShow(d, show))
		},
	}
	s.Flags().BoolVar(&show.JSON, "json", false, "Emit the machine-readable form")
	d := &cobra.Command{
		Use:   names.Diff + " <agent>",
		Short: "The effective config against the one the agent started with",
		Long: names.Expand(`Each field that changed since the agent's last start, by the hash the start
recorded, and what it takes: the next compaction, a restart and resume, or a
fresh start, the next round, for idle_timeout, or the next
start, for resume_max. Exits 0 when nothing changed, and 1 when something
changed or no start recorded a config.

  skein {config} diff builder-2`),
		Args: cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, a []string) error {
			diff.File, diff.Agent = file(c), a[0]
			dirs, _ := cmd.FoldersOrUnread() // unread, the roster's pin stands (R9): not withDirs
			return exitErr(cmd.ConfigDiff(dirs, diff))
		},
	}
	d.Flags().BoolVar(&diff.JSON, "json", false, "Emit the machine-readable form")
	c.AddCommand(s, d)
	return c
}

func setupCmd() *cobra.Command {
	c := withApply(&cobra.Command{
		Use:        names.Setup,
		SuggestFor: []string{"install"}, // the scaffold's name for it
		Short:      "Make this machine ready for the roster: the plugin, persistence, and the clones, trust and worktrees to type",
		Long: names.Expand(`After a person has signed in to everything, writes skein's plugin, registers
the project in the machine's registry. It starts nothing: skein {up} does, and on macOS
skein {up} --apply --watch loads the launchd agent, on Linux the systemd user
unit, that brings the watch back at login. skein signs nobody in (R6) and never
writes ~/.claude.json. It writes skein's plugin, and prints every other step
as the line for a person to type: the clones, the worktrees and trust. Each
folder an agent's add_dirs names that is not there is one step: the clone
when it is a repo's main clone (repos/<owner>/<name> under home), otherwise
the folder to make. check warns about the same folders.

  skein {setup}
  skein {setup} --apply`),
		Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			return exitErr(cmd.Setup(cmd.SetupOptions{File: file(c)}))
		},
	}, "Do it (default: say what would change)")
	return c
}

func upCmd() *cobra.Command {
	var o cmd.PlanOptions
	c := withApply(&cobra.Command{
		Use:        names.Up,
		SuggestFor: []string{"apply"}, // the scaffold's name for it
		Short:      "Make what runs match the roster, inside the checks on a start",
		Long: names.Expand(`Starts what is declared and not running, and starts again what crashed. An
agent idle at least its idle_timeout is asked to stand down and held asleep,
and closed once it has settled clean and pushed (R3): never one adopted,
or with idle_timeout never or unset, and never one whose last stand-down was
refused over unsaved work until it works again. While a start waits for room
(the cap, the machine, memory, its team's share or its kind's max), the agent
idle longest at its prompt in that scope is parked at once, once idle 30s, and
any other there idle past its park_after (default 3m), one park a waiter until
it lands: closed with no stand-down, its worktree
and conversation kept, until {start} or a note resumes it ({park}). A top agent,
a lead with an agent running or queued under it, and an adopted agent are never
parked nor stood down idle. {up} --apply leaves it asleep; {start}, or a note sent to it, wakes it. {stop} stands an agent down by hand. Every
start checks the cap, the team's share, a kind's max, the phase, the machine
cap, memory and the account first (R4), in the queue's order: a crashed
agent's restart, then priority, then who queued first, then the roster's.
While claude's session list can't be read, nothing starts and it ends failed (exit 1);
--watch waits for a round that reads it. Without --apply it is the
plan, each start with the config home and account it runs on. With --watch
it plans and applies again whenever room may have freed or skein.toml
changed, reading the file again each round. The Engine runs one worker per
fleet, and a command that needs the fleet's turn while a round holds it ends
busy (exit 3) and says so.

With --watch, under launchd on macOS or systemd's user manager on Linux,
the watch goes to skein's Engine, one per user on the machine: up
lists the fleet in the Engine's list, with this shell's PATH, HOME and the
launcher's and runtime's settings (a login service sources no profile),
writes the Engine's own unit, which runs skein-engine from this skein's
folder, never from PATH, loads it and returns, where none is loaded; where
skein-engine is not there, as after go install, it says so and changes nothing.
An Engine that runs is never unloaded or run again by it, whatever this shell's
PATH or git: a changed unit or a newer binary is said, and {engine} restart,
a person's, loads it. An agent's session is refused any load, unload or run
again of the Engine. The Engine runs at every login and again if it dies, and
runs each listed fleet's watch as a worker of its own, so a fault in one
fleet's watch ends no other's, and a worker that ends runs again within ten
seconds. The watch writes its lines to watch.log in the project's state
folder, a new file at midnight and seven kept, and its process's own output,
a crash trace, goes to watch.crash.log beside it. Run again, it hands the
fleet over again when its file or settings changed, and leaves the rest
alone (installing a new skein is then a person's {engine} restart). A project's own watch
unit from before the Engine is removed as its fleet is handed over.
{down} --apply takes the fleet off the Engine.

An agent stop held down is left down, by the watch too. up --apply, without
--watch, releases every hold first and starts them; the watch never releases
one, since the Engine runs it again on its own.

  skein {up}
  skein {up} --apply
  skein {up} --apply --watch`),
		Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			o.File = file(c)
			return withDirs(func(d paths.Dirs) int { return cmd.Up(d, o) })
		},
	}, "Do it (default: show the plan)")
	c.Flags().BoolVar(&o.PastLimit, "past-limit", false, pastLimitHelp+" (first round only)")
	c.Flags().StringVar(&o.Account, "account", "", accountHelp+", for every agent the rounds start until it is stopped")
	c.Flags().BoolVar(&o.Watch, "watch", false, "Plan and apply again on every stand-down, freed memory and limit reset, until interrupted")
	c.Flags().StringVar(&o.WatchBinary, "watch-binary", "", "With --watch, \"this\": have launchd run this binary for the watch, though it is not the installed skein")
	c.Flags().BoolVar(&o.JSON, "json", false, "Emit the plan in its machine-readable form, or with --apply what came of each agent")
	return c
}

func projectsCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   names.Projects,
		Short: "The projects skein knows: list them, add one, forget one",
		Long: names.Expand(`Lists every project in the machine's registry with the roster it names, and marks each whose
skein.toml is missing, unreadable or renamed. add registers a roster under the
name it holds, and forget drops a project from the list; neither touches the
roster, its state or its spool, and both say what they would do until --apply.
Run a command on one from anywhere with --project <name> or SKEIN_PROJECT.

  skein {projects}
  skein {projects} add acme ~/fleets/acme/skein.toml --apply
  skein {projects} forget acme --apply`),
		Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			return withDirs(func(d paths.Dirs) int { return cmd.Projects(d) })
		},
	}
	c.AddCommand(withApply(&cobra.Command{
		Use:   "add <name> <skein.toml>",
		Short: "Register a roster under the project name it holds",
		Long: names.Expand(`The roster must name the project it is registered as. Says what it would write until --apply.

  skein {projects} add acme ~/fleets/acme/skein.toml --apply`),
		Args: cobra.ExactArgs(2),
		RunE: func(_ *cobra.Command, a []string) error {
			return withDirs(func(d paths.Dirs) int { return cmd.ProjectsAdd(d, a[0], a[1]) })
		},
	}, "Do it (default: say what would change)"))
	c.AddCommand(withApply(&cobra.Command{
		Use:   "forget <name>",
		Short: "Drop a project from the list, leaving its roster and state",
		Long: names.Expand(`Removes the entry in the machine's registry and nothing else: the roster, the state folder and the spool stay. Says what it would do until --apply.

  skein {projects} forget acme --apply`),
		Args: cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, a []string) error {
			return withDirs(func(d paths.Dirs) int { return cmd.ProjectsForget(d, a[0]) })
		},
	}, "Do it (default: say what would change)"))
	return c
}

func downCmd() *cobra.Command {
	c := withApply(&cobra.Command{
		Use:   names.Down,
		Short: "Take the fleet off the Engine's list, which ends its watch; the Engine runs on",
		Long: names.Expand(`Takes the project off the Engine's list, which ends its watch, and removes the
project's own watch unit from before the Engine where there is one. The Engine
runs on, with a fleet left or none, and its unit stays.
It stops no agent: {stop} --all stands them down. {up}
--apply --watch brings the watch back.

  skein {down}
  skein {down} --apply`),
		Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			return withDirs(func(d paths.Dirs) int { return cmd.Down(d, cmd.DownOptions{File: file(c)}) })
		},
	}, "Do it (default: say what would change)")
	return c
}

func doctorCmd() *cobra.Command {
	var o cmd.DoctorOptions
	var edges bool
	c := &cobra.Command{
		Use:   names.Doctor,
		Short: "What this machine gives skein, and what it is missing",
		Long: names.Expand(`Reads the claude skein would run and whether its version is one skein has read,
every Claude config home (cswap's profiles, machine.toml's [accounts], the
default) with the built-in settings skein relies on in each, the account
switcher, machine.toml and the account guard, and under each home the agents of
the roster in this folder that start in it. It says the free disk and its floor,
each agent's scratch and tmp, and the size of the build caches every fleet
shares, which skein never cleans. It changes nothing, and never a
setting of Claude's. --edges lists every adapter skein links, whether the
roster names it, and the outside calls it made in the last week, from the
record. Exits 1 when something could not be read, and 4 when an access a
start needs is missing.

  skein {doctor}
  skein {doctor} --json
  skein {doctor} --edges`),
		Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			o.File = file(c)
			if edges {
				return exitErr(cmd.DoctorEdges(cmd.DoctorEdgesOptions{JSON: o.JSON, File: o.File}))
			}
			return exitErr(cmd.Doctor(o))
		},
	}
	c.Flags().BoolVar(&o.JSON, "json", false, "Emit the machine-readable form")
	c.Flags().BoolVar(&edges, "edges", false, "List every linked adapter, whether the roster names it, and its outside calls from the record")
	return c
}

func checkCmd() *cobra.Command {
	var o cmd.CheckOptions
	c := &cobra.Command{
		Use:        names.Check,
		SuggestFor: []string{"roster"}, // the scaffold's name for it
		Short:      "Check skein.toml and every config file beside it, and that the roster is one clean tree",
		Long: names.Expand(`Reads skein.toml, machine.toml, kinds/ and agents/, and checks every key and
the tree: every reports_to is an agent or the operator, there are no loops, and
a team has a lead only when it runs two or more agents. Every problem is
listed, with its line, and ends failed (exit 1). A crowded file, more than 40 lines of
keys, is a warning that names where each value belongs. In skein.toml only
[defaults] counts: the roster, its teams, phases, gate and runs live nowhere
else. An agent's settings go in agents/<name>.toml and a kind's in
kinds/<kind>.toml; an [[agent]] block holding one, or a [[kind]] block, is
refused, naming the file.

  skein {check}
  skein {check} --file ../fleet/skein.toml`),
		Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			o.File = file(c)
			return withDirs(func(d paths.Dirs) int { return cmd.CheckWith(c.Context(), d, o) })
		},
	}
	return c
}

func planCmd() *cobra.Command {
	var o cmd.PlanOptions
	c := &cobra.Command{
		Use:   names.Plan,
		Short: "The roster against what runs, and what up would do",
		Long: names.Expand(`Each difference between the roster and what runs, with the action that closes
it and the rule behind it. Each start says the config home and the account it
runs on, by label: an agent's account pin, or the default home on cswap's
active account. It changes nothing, and ends failed (exit 1) when something differs.
While claude's session list can't be read, every start is refused with why,
what tmux holds is left, and it ends failed (exit 1). With --capacity, how many agents
of each role fit on a machine machine.toml's [profiles.<name>] describes,
from what the roster's live agents cost now: one sample
each, so the plan says it is thin. Exits 1 when
a role has no sample.

  skein {plan}
    would start      builder-2  declared, not running  · home work (account-1)
  skein {plan} --json
  skein {plan} --capacity mini
  SKEIN_CLAUDE=/nonexistent/claude skein {plan}   # refused  hub  claude's session list is unread: …`),
		Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			o.File = file(c)
			return withDirs(func(d paths.Dirs) int { return cmd.Plan(d, o) })
		},
	}
	c.Flags().BoolVar(&o.JSON, "json", false, "Emit the machine-readable form")
	c.Flags().StringVar(&o.Capacity, "capacity", "", "Plan how many agents fit on this machine.toml profile instead")
	return c
}

// accountHelp is --account's help: a person's, for one command.
const accountHelp = "Run on this account, a label or auto, in place of the roster's pin (a person's flag, for this command only)"

// pastLimitHelp is --past-limit's help: a person's, for one command.
const pastLimitHelp = "Start though the account is at its limit reserve (a person's flag, for this command only)"

func startCmd() *cobra.Command {
	var o cmd.StartOptions
	c := withApply(&cobra.Command{
		Use:        names.Start + " <name>",
		SuggestFor: []string{"spawn"}, // the scaffold's name for it
		Short:      "Start one declared agent, inside the checks on a start",
		Long: names.Expand(`Starts the agent the roster declares under that name, through the project's
launcher, with Remote Control on unless the roster says otherwise.

  skein {start} builder
  skein {start} reviewer --apply
  skein {start} --project acme --apply -- builder`),
		Args: cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, a []string) error {
			f, code := file(c), 0
			if code != 0 {
				return exitErr(code)
			}
			o.File, o.Name = f, a[0]
			return exitErr(cmd.Start(o))
		},
	}, "Start it (default: say what would start)")
	c.Flags().StringVar(&o.Branch, "branch", "", "Check its worktree out on this branch (not built)")
	c.Flags().BoolVar(&o.Fresh, "fresh", false, "Start a new session though its conversation could be resumed")
	c.Flags().BoolVar(&o.PastLimit, "past-limit", false, pastLimitHelp)
	c.Flags().StringVar(&o.Account, "account", "", accountHelp)
	c.Flags().BoolVar(&o.JSON, "json", false, "Emit the plan in its machine-readable form, or with --apply what came of each agent")
	return c
}

func runCmd() *cobra.Command {
	var o cmd.RunOptions
	c := withApply(&cobra.Command{
		Use:   names.Run + " <kind> [task]",
		Short: "Start a throwaway agent of a declared kind, reporting to whoever ran it",
		Long: names.Expand(`Starts an instance of a kind in kinds/<kind>.toml, named <kind>-<4 hex>, told its task, to report
to its parent and then to stand down. It counts against the cap, its kind's
max and the parent's team. Refused at once when there is no room, or with
--wait queued until there is, and expired, exit 5, when the wait runs out.
With --wait, a start the Engine took and has not answered by the end of the wait
and 30s more ends not ready, exit 4.

  skein {run} scout "list every caller of parseRoster" --apply
  skein {run} scout "list every caller of parseRoster" --wait 30m --apply`),
		Args: cobra.RangeArgs(1, 2),
		RunE: func(c *cobra.Command, a []string) error {
			o.File, o.Kind = file(c), a[0]
			if len(a) > 1 {
				o.Task = a[1]
			}
			return exitErr(cmd.Run(c.Context(), o))
		},
	}, "Start it (default: say what would start)")
	c.Flags().StringVar(&o.Branch, "branch", "", "Start it on this branch (not built)")
	c.Flags().DurationVar(&o.Wait, "wait", 0, "Queue it for up to this long when there is no room (default: refuse at once)")
	c.Flags().BoolVar(&o.PastLimit, "past-limit", false, pastLimitHelp)
	c.Flags().StringVar(&o.Account, "account", "", accountHelp)
	return c
}

func stopCmd() *cobra.Command {
	var o cmd.StopOptions
	c := withApply(&cobra.Command{
		Use:   names.Stop + " [<name>...]",
		Short: "Stand an agent, a team or the fleet down, refusing unsaved work",
		Long: names.Expand(`Asks the session to stand down through its runtime, waits until it is settled,
then checks its worktree. A dirty tree or unpushed commits are refused, with
what is unsaved, and the agent is left running (R3). Only a clean, pushed,
settled session is closed through its launcher, and its scratch and tmp
untouched for [disk] scratch_days goes as {prune} takes it. Nothing is typed into it, and
it is never killed. A session that runs where no launcher of skein's holds it
(adopted, started by hand, in Superset or with claude --bg) is refused, exit
5: end it where it was started.

Several names stand each one down on its own: one that is refused does not hold
the others, and the summary says which stopped.

--wait bounds the whole command, its hand-off to the Engine too: where the
Engine took the stop and has not said it is done by the end of the wait and 30s
more, the command ends not ready, exit 4, with the line that asks again.

--all asks every running agent at once, except the one that ran the command, and --team every running agent of one
team, then closes each as stop NAME does, the agents that report to a lead
before the lead. It ends on one summary: who stood down clean, who was refused
and what each left unsaved, who was not running. Exit 5 when any was refused.

Before it asks, --apply holds each agent it names down (a row of the
fleet's database): the plan leaves a held agent, so a running up --apply
--watch does not start it again. The next up --apply releases every hold, and
start NAME --apply releases its one.

  skein {stop} builder
  skein {stop} builder --apply
  skein {stop} builder tester --apply
  skein {stop} --project acme --apply -- builder
  skein {stop} --all
  skein {stop} --all --apply --wait 20m
  skein {stop} --team core --apply`),
		Args: cobra.ArbitraryArgs,
		RunE: func(c *cobra.Command, a []string) error {
			f, code := file(c), 0
			if code != 0 {
				return exitErr(code)
			}
			o.File = f
			o.Name, o.Names = "", nil
			if len(a) == 1 {
				o.Name = a[0]
			} else if len(a) > 1 {
				o.Names = a
			}
			return exitErr(cmd.Stop(o))
		},
	}, "Stand it down (default: say what would happen)")
	c.Flags().DurationVar(&o.Wait, "wait", cmd.DefaultStopWait, "How long to wait for it to save its work and settle")
	c.Flags().BoolVar(&o.All, "all", false, "Every running agent, leaves first")
	c.Flags().StringVar(&o.Team, "team", "", "Every running agent of this team, leaves first")
	return c
}

func parkCmd() *cobra.Command {
	var o cmd.ParkOptions
	c := withApply(&cobra.Command{
		Use:   names.Park + " <name>",
		Short: "Close an idle agent at its prompt, to resume it later",
		Long: names.Expand(`Puts an agent away in seconds, where {stop} takes minutes. An agent idle at
its prompt is closed through its launcher with no stand-down: no NOW line, no
commit, no push, so none of the repo's gates run. Its worktree is left exactly
as it is, and its conversation is kept. Its seat and its memory are free.

A parked agent stays down: {up} --apply leaves it. {start} NAME --apply resumes
its conversation, and so does a note sent to it ({send}). A session that is
working, mid tool call, waiting on a person, or whose state could not be read
is refused, exit 5, and left running. {stop} is still the way to put away an
agent whose ticket is done.

On a loaded machine a park can take longer than its 20s: --wait bounds the whole
command, as stop's does, for the fleet's turn, for reading what runs and for the
Engine's answer. Where the Engine took the park and has not answered by then, it
says so, and its worker goes on and parks the agent once it is idle at its prompt.

  skein {park} builder-2
  skein {park} builder-2 --apply
  skein {park} builder-2 --apply --wait 3m
  skein {park} --project acme --apply -- builder-2`),
		Args: cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, a []string) error {
			f, code := file(c), 0
			if code != 0 {
				return exitErr(code)
			}
			o.File, o.Name = f, a[0]
			return exitErr(cmd.Park(c.Context(), o))
		},
	}, "Park it (default: say what would happen)")
	c.Flags().DurationVar(&o.Wait, "wait", 0, "How long to wait for the fleet's turn, for what runs to be read and for the Engine's answer (default 20s)")
	return c
}

func logCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   names.Log,
		Short: "Write to your team's run log",
		Long: names.Expand(`Writes to your team's run log, through the fleet's worker under the Engine.

  skein {log} now "<what you are doing>" --apply`),
		Args: cobra.NoArgs,
	}
	var lineFile string
	now := withApply(&cobra.Command{
		Use:   "now <text>",
		Short: "Write your NOW line in your team's run log",
		Long: names.Expand(`Writes one line, NOW (<you>): <HH:MM>Z <text>, as the last line of today's
log in your team's run log, on its repo's default branch. You run no git and
need no push right: the fleet's worker under the Engine writes it as you,
through the forge, in the order the lines were asked for. A line that meets
the log moved by another is read and written again, [runlog] push_retries
times (2 unless skein.toml says); past that it says so and exits 1, and so
does a forge or a branch rule that refuses the write, naming it. A line no
worker takes is held on this machine: it says so and why, exits 0, and the
fleet's next worker writes it, so don't send it again.

Without --apply it says the line and the file and writes nothing.

A line that holds what looks like a secret is refused. --body-file (- for
stdin) takes the line from a file, for words about a command: a harness's
deny rule reads the command line, and a line that only names a forbidden
command is refused there. It runs nothing and is no way to run one. The
line's text is then not said back, and the same limits hold.

  skein {log} now "picked up the stand-down fix; PR next"
  skein {log} now "proved tree 3f2a9c1" --apply
  skein {log} now --body-file line.txt --apply`),
		Args: func(c *cobra.Command, a []string) error {
			if lineFile != "" {
				return cobra.NoArgs(c, a)
			}
			return cobra.MinimumNArgs(1)(c, a)
		},
		RunE: func(c *cobra.Command, a []string) error {
			return exitErr(cmd.LogNow(c.Context(), cmd.LogNowOptions{File: file(c), Text: strings.Join(a, " "), BodyFile: lineFile}))
		},
	}, "Write it (default: say what would be written)")
	now.Flags().StringVar(&lineFile, "body-file", "", "The line from this file, - for stdin, so its words are not in the command")
	c.AddCommand(now)
	return c
}

func warmCmd() *cobra.Command {
	var again bool
	c := withApply(&cobra.Command{
		Use:   names.Warm,
		Short: "Run this worktree's setup step where it is due",
		Long: names.Expand(`A repo's setup step (skein.toml, [repos."owner/name".setup]) is a
command run in a worktree under a job: in a worktree it has never run in,
and, where it says so, when files it names change. {warm} reads whether it is
due here, and why; with --apply it runs it and records the run.

  skein {warm}
  skein {warm} --apply
  skein {warm} --again --apply`),
		Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			f := file(c)
			return withDirs(func(d paths.Dirs) int { return cmd.Warm(c.Context(), d, f, again) })
		},
	}, "Make them (default: say what would happen)")
	c.Flags().BoolVar(&again, "again", false, "Run the step whether it is due or not")
	return c
}

func jobCmd() *cobra.Command {
	var asJSON, shell, again, detach bool
	var runID string
	c := &cobra.Command{
		Use:   names.Job + " [<name> -- <command>…]",
		Short: "Run a heavy command holding one of the machine's job slots, list who holds them, or stop one",
		Long: names.Expand(`machine.toml's [jobs.<name>] names how many of a heavy job run at once across
every project, and the commands that need a slot. skein {job} <name> -- <command>
waits for a slot, in turn, runs the command holding it, and exits with its
status. While the disk is below [disk] available it waits first, saying
"disk below floor", the Engine's next round prunes the agents' folders for it,
and a watch tells the agent's lead once. The turn is the machine's, the same from every project: the job's
first (first = ["e2e"] unless it names its own) from any project, then
whoever asked first across every project; skein {job} prints each job's
rule and why each waiter is where it is. A crash frees the slot. With no
name it lists each job's slots and who waits, each agent as project/agent
with its lead and the roster that names it, read from the machine's
registry, since a holder may be another project's. skein's plugin denies a bare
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
command, with the caller's PATH. Each run pays the shell's start.
A command a job's [jobs.<name>.proves] names for a tier proves that tier of
the tree it runs on, where its worktree is clean: a run that exits 0 and
leaves the tree as it found it is kept as the proof (skein {proven} --tier).
A second run of the same command on a proven tree is not made: skein {job}
says when and by whom it was proven and exits 0. --again runs it anyway.

A run that may outlast the call that starts it, as a gate longer than a tool's
own time limit does, takes --detach: it runs in a session of its own, waits
for its slot and holds it there, and its id is printed at once. skein {job}
wait <id> reads how it ended from any later call.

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
	c.Flags().BoolVar(&asJSON, "json", false, "Emit the slots in the machine-readable form")
	c.Flags().BoolVar(&shell, "shell", false, "Run the command through the caller's $SHELL, interactive, so its startup files' functions and aliases apply")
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
		Short: "Wait for a detached run to end, and exit with its status after the last of its log",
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
	c.Flags().BoolVar(&o.JSON, "json", false, "Emit how the run stands in the machine-readable form")
	return c
}

// jobHistoryCmd is skein job history: the machine's job runs as the Engine
// keeps them.
func jobHistoryCmd() *cobra.Command {
	var o cmd.JobHistoryOptions
	c := &cobra.Command{
		Use:   "history",
		Short: "List this machine's heavy-job runs: queued, started, ended, exit and load",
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
	c.Flags().DurationVar(&o.Since, "since", 0, "Only the runs started within this time, such as 24h")
	c.Flags().StringVar(&o.Agent, "agent", "", "Only this agent's runs")
	c.Flags().BoolVar(&o.JSON, "json", false, "Emit the runs in the machine-readable form")
	return c
}

// jobStopCmd is skein job stop: an agent ends its own run, and a
// person any run, the plan first.
func jobStopCmd() *cobra.Command {
	return withApply(&cobra.Command{
		Use:   "stop [<name>]",
		Short: "Stop a heavy job's run: an agent its own, a person any, with --apply",
		Long: names.Expand(`From an agent's session it stops that agent's own runs of the job, or of every
job with no name, at once, and says which; another agent's run is refused,
naming whose it is. From a terminal it lists the runs it would stop, and
--apply stops them, whoever's they are. A run is found by the slot it holds
and ended by the process tree skein job made for it, never by a pid or a
pattern.
A job is not a session: a session id is refused.

  skein {job} stop
  skein {job} stop heavy-test
  skein {job} stop heavy-test --apply`),
		Args: cobra.MaximumNArgs(1),
		RunE: func(_ *cobra.Command, a []string) error {
			name := ""
			if len(a) == 1 {
				name = a[0]
			}
			return withDirs(func(d paths.Dirs) int { return cmd.JobStop(d, name, !cmd.Console().DryRun()) })
		},
	}, "Stop the runs the plan names")
}

func openCmd() *cobra.Command {
	return &cobra.Command{
		Use:   names.Open + " <name>",
		Short: "Print the line that opens an agent's session where a person can talk to it",
		Long: names.Expand(`Prints the command of the first opener that holds the session: claude attach,
in the session's own config home, for a background session, or the tmux attach
line for one tmux holds. It runs nothing: paste it into your terminal.

  skein {open} builder-2`),
		Args: cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			return exitErr(cmd.Open(cmd.OpenOptions{File: file(c), Agent: args[0]}))
		},
	}
}

func releaseCmd() *cobra.Command {
	c := withApply(&cobra.Command{
		Use:   names.Release + " <name>",
		Short: "Deliver the notes held for an agent, waking it if it sleeps",
		Long: names.Expand(`Delivers the notes skein holds in the agent's inbox, oldest first. An agent
that runs has its hook nudged to deliver them. One that is not running is
started, or resumed where it has a conversation, with them as its first
prompt, inside the checks on a start, and queued when there is no room. A stop
holds an agent down: the notes wait until skein {start} or skein {up} --apply.

  skein {release} builder-2
  skein {release} builder-2 --apply`),
		Args: cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, a []string) error {
			f, code := file(c), 0
			if code != 0 {
				return exitErr(code)
			}
			return exitErr(cmd.Release(cmd.ReleaseOptions{File: f, Name: a[0]}))
		},
	}, "Deliver them (default: say what would be delivered)")
	return c
}

func sendCmd() *cobra.Command {
	var body, ticket, withdraw, decides, opinion string
	var held bool
	c := withApply(&cobra.Command{
		Use:   names.Send + " <name> [<text>]",
		Short: "Send a note to an agent through skein, waking it if it sleeps",
		Long: names.Expand(`Posts the note to the agent's inbox, from whoever runs it, and delivers it as
skein {release} does: through the hook of an agent that runs, or as the first
prompt of one started or resumed for it, inside the checks on a start. A session
that is not running cannot be sent a message any other way. A stop holds an
agent down: the note waits until it starts. A running skein {up} --apply --watch
wakes an on-demand agent for a note too.

send waits for the fleet's turn no longer than the roster's [send] wait (30s
unless it says, at most 45s, short of the Engine's minute on a command). Past it,
the note waits in the inbox and the fleet's next round delivers it: it nudges an
agent idle at its prompt and starts a stopped or parked one, so no second
command is needed. An agent whose hook does not take a note, idle at its
prompt, is parked, and the next round resumes it with the note.

An agent of another project on this machine, named <project>/<name> or by
a name only another registered project declares, is refused, naming its
lead there and the lead to ask instead: a note across projects is the
scope rule's, not send's.

A note holds 1000 bytes: it is a pointer, not a report. A longer text
goes in a file, sent with --body-file (- for stdin): skein keeps it beside
the agent's inbox and sends a note of its first line and where the rest is.

  skein {send} builder-2 "ticket 41 is yours: the PR, its test, then tell me"
  skein {send} builder-2 "ticket 41 is yours" --apply
  skein {send} designer --body-file brief.md --apply

A note about a ticket (its url in the text, or --ticket) is dropped, unread and
with its sender told, once that ticket closes or moves to another milestone, and
one held past the roster's held_note_ttl (12h unless it says) is dropped too. A
newer note from the same sender about the same ticket replaces a held one. The
sender takes a held note back with --withdraw, and --held lists them.

  skein {send} builder-2 "ticket 41 is yours" --ticket owner/repo#41 --apply
  skein {send} builder-2 --held
  skein {send} builder-2 --withdraw send-1a2b3c4d --apply

While the phase is unattended, a question that climbs to a person goes to the
agent's lead instead, with the line that answers it: the answer is the note, and
--decides keeps it as the question's decision, which the morning report lists.

  skein {send} builder-2 "take the second" --decides "builder-2|ask|2026-12-08T03:00:00Z" --apply`),
		Args: func(c *cobra.Command, a []string) error {
			if body != "" || held || withdraw != "" {
				return cobra.ExactArgs(1)(c, a)
			}
			return cobra.ExactArgs(2)(c, a)
		},
		RunE: func(c *cobra.Command, a []string) error {
			f, code := file(c), 0
			if code != 0 {
				return exitErr(code)
			}
			o := cmd.SendOptions{File: f, Name: a[0], BodyFile: body, Ticket: ticket, Withdraw: withdraw, List: held, Decides: decides, Opinion: opinion}
			if len(a) > 1 {
				o.Text = a[1]
			}
			return exitErr(cmd.Send(o))
		},
	}, "Post it and wake the agent (default: say what would happen)")
	c.Flags().StringVar(&body, "body-file", "", "Send a long note from this file, - for stdin: kept beside the inbox, with a pointer note sent")
	c.Flags().StringVar(&ticket, "ticket", "", "The ticket the note is about, its url or owner/repo#N: the note is dropped when it closes or moves (default: the first url in the text)")
	c.Flags().StringVar(&withdraw, "withdraw", "", "Take back the held note with this id, one you sent")
	c.Flags().BoolVar(&held, "held", false, "List the notes you sent that are still held for the agent")
	c.Flags().StringVar(&decides, "decides", "", "The question the note answers, the key its note named: kept as that question's decision")
	c.Flags().StringVar(&opinion, "opinion", "", "With --decides, the agent whose opinion the answer took")
	return c
}

func assignCmd() *cobra.Command {
	return stub(withApply(&cobra.Command{
		Use:    names.Assign + " <name> <ticket>",
		Hidden: true,
		Short:  "Record what an agent is assigned, in its team's run log",
		Long: names.Expand(`Written by a lead or the hub, with who gave it and when. The view reads it.

  skein {assign} builder-2 41 --apply`),
		Args: cobra.ExactArgs(2),
	}, "Record it (default: say what would be written)"))
}

func statusCmd() *cobra.Command {
	var o cmd.StatusOptions
	c := &cobra.Command{
		Use:     names.Status,
		Aliases: []string{names.PS},
		Short:   "Every declared agent and its state",
		Long: names.Expand(`Each agent in the roster with its state, one of the eleven skein knows, read from
the runtime's own reports for the agent. A session whose reports cannot be read
is unknown, with why, and never idle. While claude's session list can't be
read it ends failed (exit 1), and an agent no live record speaks for is unknown. Sessions
skein did not start are counted and left alone. It only reads.

  skein {status}
  skein {status} --tree
  skein {ps} --json`),
		Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			o.File = file(c)
			return withDirs(func(d paths.Dirs) int { return cmd.Status(d, o) })
		},
	}
	c.Flags().BoolVar(&o.JSON, "json", false, "Emit the machine-readable form")
	c.Flags().BoolVar(&o.Tree, "tree", false, "Draw the reporting tree")
	c.Flags().BoolVar(&o.Others, "others", false, "List the sessions skein did not start, not only count them")
	c.Flags().StringVar(&o.Format, "format", "", "The machine-readable shape, implying --json: "+strings.Join(cmd.Formats(), " or ")+" (default "+cmd.FormatSkein+")")
	return c
}

func reportCmd() *cobra.Command {
	var o cmd.ReportOptions
	c := &cobra.Command{
		Use:   names.Report,
		Short: "The morning report: what needs you, what was proven, and the night's failures",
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
		Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			o.File = file(c)
			return withDirs(func(d paths.Dirs) int { return cmd.MorningReport(d, o) })
		},
	}
	c.Flags().StringVar(&o.Since, "since", "", "Where the night starts: 18:00, 12h, or a date and time (default 18:00)")
	c.Flags().BoolVar(&o.JSON, "json", false, "Emit the machine-readable form")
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

// exportCmd writes a fleet's database to Parquet through the Engine:
// hidden, as the Engine is.
func exportCmd() *cobra.Command {
	var o cmd.ExportOptions
	c := withApply(&cobra.Command{
		Use:   names.Export + " <fleet>",
		Short: "Export a fleet's database to Parquet",
		Long: names.Expand(`The Engine writes every table of the fleet's database to a Parquet file of its
own, in a new folder beside the database, with a manifest of the rows and a sum
of the files, and checks the folder before it answers. --name names the folder;
the time in UTC when unset, which the --apply line repeats.

  skein {export} acme
  skein {export} acme --name before-move --apply`),
		Args: cobra.ExactArgs(1),
		RunE: func(run *cobra.Command, args []string) error {
			o.Fleet = args[0]
			return withDirs(func(d paths.Dirs) int { return cmd.Export(run.Context(), d, o) })
		},
	}, "Write it (default: say what would be written)")
	c.Flags().StringVar(&o.Name, "name", "", "The export's folder name")
	return c
}

// backupCmd copies the Engine's databases into a folder: hidden, as the
// Engine is.
func backupCmd() *cobra.Command {
	c, _ := newBackup()
	return c
}

// newBackup is backup, and where its --json is kept, for data backup's.
func newBackup() (*cobra.Command, *bool) {
	var o cmd.BackupOptions
	c := withApply(&cobra.Command{
		Use:   names.Backup,
		Short: "Back up the Engine's databases into a folder",
		Long: names.Expand(`The Engine writes its machine's database and each owned fleet's, one file
each, while agents run. The folder is --to, or [backup] to in machine.toml, and
the newest --keep of each database stay there ([backup] keep, 7 unless set).

  skein {backup} --to ~/backups
  skein {backup} --to ~/backups --apply`),
		Args: cobra.NoArgs,
		RunE: func(run *cobra.Command, _ []string) error {
			return withDirs(func(d paths.Dirs) int { return cmd.Backup(run.Context(), d, o) })
		},
	}, "Write them (default: say what would be written)")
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

func restoreCmd() *cobra.Command {
	var o cmd.RestoreOptions
	c := withApply(&cobra.Command{
		Use:   names.Restore,
		Short: "Restore a database from its newest backup",
		Long: names.Expand(`The Engine puts the newest backup of the fleet's database in its place, and
keeps the one it replaced beside it. The folder is --from, or [backup] to in
machine.toml. The plan names the backup, its age and how many ledger lines were
written since. After the restore the ledger's chain is checked. Only a person
applies it. --machine restores the machine's own database instead, which holds
no ledger.

  skein {restore} --from ~/backups
  skein {restore} --from ~/backups --apply`),
		RunE: runWithDirs(func(run *cobra.Command) { o.File = file(run) }, func(run *cobra.Command, d paths.Dirs) int { return cmd.Restore(run.Context(), d, o) }),
	}, "Restore it (default: say what would be restored)")
	c.Args = cobra.NoArgs
	c.Flags().StringVar(&o.From, "from", "", "The folder the backups are in")
	c.Flags().StringVar(&o.Backup, "backup", "", "The backup the plan named: refused once it is no longer the newest")
	c.Flags().BoolVar(&o.Machine, "machine", false, "Restore the machine's own database, not the fleet's")
	return c
}

// engineVerb is one of a person's `skein engine` commands that acts on the
// Engine's program: a dry run, asking ask at a terminal, without --apply.
func engineVerb(use, short, ask string, run func(context.Context, paths.Dirs) int) *cobra.Command {
	return withApply(&cobra.Command{
		Use:   use,
		Short: short,
		Args:  cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			return withDirs(func(d paths.Dirs) int { return run(c.Context(), d) })
		},
	}, ask)
}

// personsOnly refuses a process of the Engine's own to an agent, saying
// what was not done: the other engine commands refuse in their own words.
func personsOnly(not string) func(*cobra.Command, []string) error {
	return func(*cobra.Command, []string) error {
		who := os.Getenv("SKEIN_AGENT") //nolint:forbidigo // who runs the command: skein sets SKEIN_AGENT in every session it starts
		if who == "" {
			return nil
		}
		return exitErr(ending.As(ending.Refused, ui.End(ui.Refused(not+": "+who+" is an agent, and the engine commands are a person's"))))
	}
}

// engineCmd is the Engine, one per user on the machine; a person needs it
// where the Engine is down, to start or restart it, and to read its log.
func engineCmd() *cobra.Command {
	var asJSON bool
	look := func(run *cobra.Command, _ []string) error {
		return withDirs(func(d paths.Dirs) int { return cmd.EngineLookRun(run.Context(), d, asJSON) })
	}
	c := &cobra.Command{
		Use:   names.Engine,
		Short: "Engine: skein's background service; it runs while your agents do",
		Args:  cobra.NoArgs,
		RunE:  look,
	}
	c.Flags().BoolVar(&asJSON, "json", false, "Print the state as JSON")
	status := &cobra.Command{
		Use:   names.Status,
		Short: "The Engine's state, as with no command",
		Args:  cobra.NoArgs,
		RunE:  look,
	}
	status.Flags().BoolVar(&asJSON, "json", false, "Print the state as JSON")
	c.AddCommand(status)
	enable := engineVerb(names.Enable, "Start the Engine at login; it neither starts nor stops it now", "Turn start at login on", cmd.EngineEnable)
	c.AddCommand(enable)
	disable := engineVerb(names.Disable, "Do not start the Engine at login; it neither starts nor stops it now", "Turn start at login off", cmd.EngineDisable)
	c.AddCommand(disable)
	c.AddCommand(engineVerb(names.Start, "Start the Engine through the service manager, and list the fleets it resumes", "Start the Engine", cmd.EngineStart))
	var o cmd.EngineStopOptions
	stop := engineVerb(names.Stop, "Stop the Engine, which then stays stopped until it is started; refused while agents run", "Stop the Engine", func(ctx context.Context, d paths.Dirs) int { return cmd.EngineStop(ctx, d, o) })
	stop.Flags().BoolVar(&o.Park, "park-first", false, "Park each agent idle at its prompt before the Engine stops; one that can't be parked stops nothing")
	stop.Flags().BoolVar(&o.WithAgents, "with-agents", false, "Stand every running agent down first, after the word stop is typed")
	stop.Flags().BoolVar(&o.Yes, "yes", false, "With --with-agents, answer that question in advance")
	c.AddCommand(stop)
	c.AddCommand(engineVerb(names.Restart, "Stop the Engine and start it again", "Restart the Engine", cmd.EngineRestart))
	var follow bool
	logs := &cobra.Command{
		Use:     names.Logs,
		Aliases: []string{names.Log},
		Short:   "Print the last lines of the Engine's log",
		Args:    cobra.NoArgs,
		RunE: func(run *cobra.Command, _ []string) error {
			return withDirs(func(d paths.Dirs) int { return cmd.EngineLog(run.Context(), d, follow) })
		},
	}
	logs.Flags().BoolVarP(&follow, "follow", "f", false, "Print each new line until interrupted")
	c.AddCommand(logs)
	var w cmd.EngineWorkerOptions
	worker := engineVerb(names.Worker, "Run one fleet's rounds, as the Engine runs them in a process of their own", "Apply each round's plan: the Engine starts its workers with it", func(ctx context.Context, d paths.Dirs) int { return cmd.EngineWorker(ctx, d, w) })
	worker.PreRunE = personsOnly("the fleet's worker was not run")
	worker.Flags().StringVar(&w.Roster, "roster", "", "The fleet's skein.toml, by its full path")
	worker.Flags().StringVar(&w.RestedAt, "rested-at", "", "When the Engine stopped by itself: the first round waits until something has moved since")
	worker.Flags().StringVar(&w.Log, "log", "", "Write the rounds' lines to this file, a new one each day, seven kept")
	c.AddCommand(worker)
	c.Long = names.Expand(`The Engine runs every fleet handed to it, a worker each. With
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

// verifyCmd checks a fleet's ledger as the Engine keeps it.
func verifyCmd() *cobra.Command {
	var o cmd.VerifyOptions
	c := &cobra.Command{
		Use:   names.Verify,
		Short: "Check the fleet's ledger as the Engine keeps it",
		Long: names.Expand(`Asks skein-engine for the fleet's ledger, as the Engine keeps it in the fleet's
database, and checks each machine's chain on its own: every line's digest is its
payload's, and every line is chained to the one before it. It prints one line a
machine, the chain whole with its head, or the line where it breaks. It asks the
Engine through its socket, never opens the database, and only reads.
Exits 0 when every chain holds, 1 when one breaks, 4 when the Engine could not be read.

  skein {verify}
  skein {verify} --machine box`),
		Args: cobra.NoArgs,
		RunE: runWithDirs(func(c *cobra.Command) { o.File = file(c) }, func(c *cobra.Command, d paths.Dirs) int { return cmd.Verify(c.Context(), d, o) }),
	}
	c.Flags().StringVar(&o.Machine, "machine", "", "check only this machine's chain")
	c.Flags().BoolVar(&o.JSON, "json", false, "Emit the machine-readable form")
	return c
}

// usageCmd asks app/usage through cmd.Usage; --resources is not built,
// its answer a NotBuiltError, refused as a stub is.
func usageCmd() *cobra.Command {
	var o cmd.UsageOptions
	var resources bool
	c := &cobra.Command{
		Use:   names.Usage,
		Short: "Tokens per agent over the day and the week, against its ceiling",
		Long: names.Expand(`Reads skein-engine's rows: each agent's tokens (input, output and cache
writes; cache reads left out) over [budgets]' day_window and week_window, the
last 24 hours and 7 days where unset, its account, and its ceiling, per_run,
none where no file sets it. A day past warn_at of the ceiling (80% where
unset) is warn, and past it is past: a budget warns and never stops an agent.
Then the week's tokens by the kind of action that spent them, and the share of
input the cache served, by model. Tokens skein-engine could not give are
unread, never 0. With --resources, each agent's, role's and project's memory
and CPU over the samples skein's sampler keeps (not built); skein {plan}
--capacity shows one sample of each live agent.

  skein {usage}
  skein {usage} --json
  skein {usage} --resources`),
		Args: cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			if resources {
				var nb *usage.NotBuiltError
				if err := usage.Resources(c.Context()); errors.As(err, &nb) {
					return exitErr(cmd.NotBuilt(nb.Command))
				}
			}
			o.File = file(c)
			return withDirs(func(d paths.Dirs) int { return cmd.Usage(c.Context(), d, o) })
		},
	}
	c.Flags().BoolVar(&o.JSON, "json", false, "Emit the machine-readable form")
	c.Flags().BoolVar(&resources, "resources", false, "Memory and CPU per agent, role and project, from the sampler's history (not built)")
	return c
}

func tuiCmd() *cobra.Command {
	return &cobra.Command{
		Use:    names.TUI,
		Short:  "Now bare skein, which opens the app",
		Hidden: true,
		Long: names.Expand(`Refuses, naming bare skein: skein on its own at a terminal opens the app
now. It exits 2 with that one line and opens nothing, for one release.

  skein`),
		Args: cobra.ArbitraryArgs,
		RunE: func(*cobra.Command, []string) error {
			return exitErr(ending.As(ending.Usage, ui.End(ui.Refused(names.Tool+" "+names.TUI+": now "+names.Tool))))
		},
	}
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
	c.Flags().BoolVar(&asJSON, "json", false, "Emit the machine-readable form")
	return c
}

// hookCmd is the entrypoint a runtime runs for each event:
// skein hook <runtime> <event>, always exit 0 where it only records.
// hook list is what a person reads.
func hookCmd() *cobra.Command {
	c := &cobra.Command{
		Use:        names.Hook + " <runtime> <event> [guard]",
		SuggestFor: []string{"brief"}, // the scaffold's name for it
		Short:      "The hook a runtime runs for each event, and what is passed where",
		Long: names.Expand(`Run by the agent runtime, never typed: skein passes it to every session it
starts, for that launch only. A hook that only records exits 0 whatever went
wrong (R9). To see what is passed where:

  skein {hook} list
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
	c.AddCommand(hookFloorCmd())
	c.AddCommand(stub(&cobra.Command{
		Use:   names.List,
		Short: "What skein passes to each runtime, and where. It only reads",
		Long: names.Expand(`Each runtime's hook events, the line skein passes for each, and where it is
passed: a launch flag, the plugin, or a settings file.

  skein {hook} list`),
		Args: cobra.NoArgs,
	}))
	return c
}

// hookFloorCmd is hook floor: an agent's start context, by part.
func hookFloorCmd() *cobra.Command {
	var asJSON bool
	c := &cobra.Command{
		Use:   names.Floor + " <agent>",
		Short: "What a start puts in the agent's context before any work, by part. It only reads",
		Long: names.Expand(`The agent's start context, part by part: skein's brief and skills, the
plugins and the config home's skills the runtime lists, and the runtime's own
tool definitions and system prompt, each in tokens, estimated as the bytes over
skein.toml's [brief] chars_per_token (4 unset). Each part is read before the
roster's cuts and after them, as the agent starts. A part that can't be read
says unread, never 0, and the total says the start context is more than it
counts. It names the keys that cut what is on: plugins_enabled and
skills_enabled in the runtime block of the agent's or its kind's file, and
[brief] max_chars in skein.toml, which caps skein's brief.

  skein {hook} floor builder-2
  skein {hook} floor builder-2 --json`),
		Args: cobra.ExactArgs(1),
	}
	c.Flags().BoolVar(&asJSON, "json", false, "Emit the machine-readable form")
	c.RunE = func(c *cobra.Command, a []string) error {
		o := cmd.FloorOptions{File: file(c), Agent: a[0], JSON: asJSON}
		return withDirs(func(d paths.Dirs) int { return cmd.Floor(d, o) })
	}
	return c
}

// initAsker is what init's wizard asks through: the session. A test swaps it
// for one that backs out at a question, which lines can't.
var initAsker = func() cmd.InitAsker { return cmd.Console() } //nolint:gochecknoglobals // a test's seam
