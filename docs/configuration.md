# Configuration

What goes in each file is in [how skein works](how-it-works.md). This page takes the
keys a fleet or a machine sets beyond the roster itself: the machine's limits, notices,
the record, permissions, a repo's hooks, the launcher, the rounds and the morning report.

`machine.toml` is `~/.config/skein/machine.toml` on Linux and macOS, or
`$XDG_CONFIG_HOME/skein/machine.toml` where that is set, and the examples below name it so.
On Windows itself it is `%LOCALAPPDATA%\skein\machine.toml`, and no `XDG_*` variable is read
there: [skein on Windows](wsl.md#where-skeins-folders-are-on-windows-itself) lists every
folder. `skein doctor` prints the ones it uses.

## The machine

**A floor per fleet.** The cap's places are shared by every fleet on the machine.
`machine.toml` can give a fleet a floor, a count of those places it keeps:

```
# ~/.config/skein/machine.toml
cap = 12
[fleets.acme]   # the fleet's name, as its skein.toml gives it
floor = 3
```

The sharing rule is first come, first served: a fleet below its floor takes any free place,
and a fleet at or above it takes one only while more places are free than the other fleets'
floors still hold. A start the rule turns away is held as one at the machine cap is, and
nothing running is stopped to give a place back. `skein fleet check` refuses a floor under 0, and
floors that add up to more than the cap. With floors and no `cap`, the cap is derived from
the machine's cores and memory, by `[memory]`'s numbers: starts are held to it, and `skein fleet check`
holds the floors to it. In a Linux container the memory that is derived from,
`/proc/meminfo`, is the host's, not the container's cgroup limit.

**A screen is driven only while nobody is at it.** On a machine whose `machine.toml` has
`[guards.gui]`, a call that drives the screen (a computer-use or browser tool, or a shell line
that runs a program which sends keystrokes or clicks) is held while the screen is locked or a person used the
keyboard or pointer within `idle`. A shell line that sends them is held however free the screen is,
unless it first activates the app they are for, since they would go to whatever is in front: bring
that app to the front earlier in the same line, `osascript -e 'tell application "Notes" to activate' &&
cliclick c:200,300`. An `activate` after the click, or of another app than the one the line tells to
type, does not count, nor does the word alone, as in `conda activate`. `commands`
name programs: a pattern holds a line only where its match begins in the name of a program the line
runs, so `which cliclick` and an install pass. A program that `xargs`, `find -exec` or `caffeinate`
runs counts as run. A program given no script of its own, as `osascript` at the end of a pipe or
before a heredoc, is matched against the whole line, and so are one that `xargs` runs, a shell
reading a pipe and a program that is a variable. A
reading the system doesn't give doesn't hold a call, and the event record says what was unread: macOS
gives both, Windows gives them to a program of the session at the machine's own screen, and Linux gives
neither. Keys and clicks an agent sends may count as input. Set `mode = "measure"` first: every call goes through, and each one that would have
been held is recorded as `measure` under the agent's name, so you can count what holding would
cost.

```
# ~/.config/skein/machine.toml
[guards.gui]
mode = "measure"   # or "hold", the default
idle = "60s"       # since the last keyboard or pointer input
# tools = ["mcp__computer-use__*", "mcp__claude-in-chrome__*"]   # the defaults
# commands = ['\bosascript\b.*\b(keystroke|key code|click)\b', '\bcliclick\b']
```

**Keeping a machine awake.** `hold_awake = "while-working"` in machine.toml keeps a Mac
(caffeinate) or a Linux machine (`systemd-inhibit`) from idle sleep while any session skein
started is running. Where logind or polkit refuses the hold, as on an ssh or headless
session, the session starts anyway and its start event says the machine may sleep.

**Several Claude accounts.** skein reads every Claude config home on the machine, and an
agent may pin one by label (`account = "work"`). The plan says where each start runs.

**Account switches.** When the machine's login moves to another account, Claude holds each
running session at "This session belongs to another account" until a person answers, and
again at a second screen after "Copy to <account> and continue". `[accounts] approve_moves =
true` in machine.toml has a start approve, in the config home it starts in, each move between
the accounts that home has known (Claude's `approvedAccountMoves`, beside the folder trust), so
no dialog follows. It is the dialog's "Continue, and don't ask again" given in advance, which
shares a conversation's history with the other account, so it is off unless you set it and it
belongs to the machine, not to a fleet. Off, the plan says the dialog may appear.

A turn the switch cuts off ends on "This session belongs to another account, so nothing was
sent", and the session asks which account to use at its next message. `skein agent` shows such an
agent as `waiting on you`, with what to do.

`account_dialog` in the roster (`fresh`, `resume` or `report`) applies at a start only. It says what
a start does with a conversation another account wrote, and changes nothing in a session that
already runs when the login moves. Such a session stays as it is until a person answers its dialog,
or until it is paused and started again, when `account_dialog` decides. `approve_moves` is written
before a start too, never at the moment of a switch. What is typed into the dialog is lost, so skein
types nothing into a session whose pane shows it: the relink is logged `unlinked`, and `skein agent`
says the agent waits at the dialog. A note is handed over by the session's hook and never typed, and
the session reads it once the dialog is answered.

A switch also drops Remote Control from every session that runs with it (`remote_control`).
After one, skein links each such agent again once it is idle at its prompt, in two steps:

1. The `relink`. skein types `/remote-control` into the session, reads its pane, and presses
   Enter only on "Enable Remote Control" or on the linked panel's "Continue". It logs
   `relinked` once the session's own record holds a link, and `unlinked` with why when none
   comes. Where an account is unread it types nothing, and `skein fleet start -n` says which one is.
   It tries three times for one account, then leaves the agent to you. A link it
   made that is gone later is made again; one your start made, and you turned off, is left. Since Claude Code
   2.1.347 the line takes no name, so the agent comes back as `<agent>`, without its fleet.
   Before that version skein types the full name after it.
2. The full name, `<fleet> · <agent>`, which only a start gives. Once the agent has been idle
   30 seconds, a round of the fleet's loop in the Engine pauses it and the next one
   resumes its conversation. That shares the conversation with the new account, so skein does
   it only with `approve_moves` on, or `account_dialog = "resume"` in the roster, and only when
   the resume would pass every guard at that moment.

`skein fleet start -n` and `skein agent` name each agent that has no link or the short name, and say why. A launcher
that cannot type leaves only the second step. `[accounts] relink = false` in machine.toml turns both
off; unset is on.

**Plans differ in their limits.** A plan has a five-hour window where it has one, a weekly window
across every model always, and, on some plans, a weekly window of its own for one model. The
account guard holds a start at `[guards] account_reserve` (95%) in each window it weighs: the
five-hour and the weekly one for every agent, and a model's own week only for an agent on that
model, which machine.toml maps to the window's name as cswap reads it:

```
# ~/.config/skein/machine.toml
[accounts.scoped]
"<model, as the config writes it>" = "<the window's name, as cswap shows it>"
```

A start held there is queued to that week's reset, and the plan names the window (`one-a is at
97% of its <window> 7-day limit`). A window that was not read refuses the start; `--past-limit`
lifts a full window, scoped or not, never an unread one. `skein doctor` lists every window each
account's reading holds, named the same way.

**Budgets.** `[budgets]` in skein.toml sets a run's tokens (`per_run = { tokens = 2_000_000 }`)
and a work item's (`per_item`), and `warn_at`, the percent of a budget at which skein warns (80
when unset). A kind's file may set its own: `budget = { per_run = { tokens = 300_000 } }`. A
budget warns and never stops an agent: stopping is yours, so `skein fleet check` refuses a `mode`. A budget
nothing sets is none; one that can't be read is unread, never 0. A budget's tokens are input,
output and cache writes; cache reads are left out. `skein fleet usage` shows each agent's tokens over
`day_window` and `week_window` (the last `"24h"` and `"7d"` when unset, a length above 0 that
`skein fleet check` holds), its account, its ceiling (`per_run`, or none), and whether its tokens over
`day_window` are past `warn_at` of it. An instance takes its kind's budget; a session skein did
not start shows its tokens with the verdict `none`; then the week's tokens by the kind of action
and the share of input the cache served, by model. `--json` prints the same. Without
skein-engine, the tokens are unread. `skein agent` and the morning report name each agent whose day is
at `warn_at` of its ceiling or past it, and each open work item at `warn_at` of its `per_item` or
past it. Each round of the fleet's loop tells the agent's lead once per item and budget,
through its inbox and never a person's channel, and the history keeps a `budget.warned` line. None
of this stops an agent.

**This machine's launcher.** A roster names one launcher for every machine that runs it. A
machine that has another names its own in `machine.toml`, and `skein.toml` stays as it is:

```
# ~/.config/skein/machine.toml
[launcher]
kind = "tmux"   # or superset, orca or claude
```

It is over the roster's launcher and over each one a kind's or an agent's file names, so every
agent on this machine runs on it. `skein doctor` says which launcher is used and the file and
line that named it, and `skein agent show NAME` says so for one agent. Pause the fleet's agents
before you change it: a running session stays on the launcher that started it.

**The ssh launcher, opt-in.** machine.toml can name another machine of yours that skein
reaches over ssh: machine.toml's `[launcher]` with `kind = "ssh"` and the
`host`. It is never a roster's key and never a default. skein runs the system `ssh` by its
argv in batch mode, as you, with your own keys and `known_hosts`, and still listens on
nothing and holds no credential. The key is read and checked, and no start runs over
ssh. [SECURITY.md](../SECURITY.md) says what you
trust with it.

## Paradev

[Paradev](https://paradev.com), called Superset before, is a desktop app that gives each agent a
workspace of its own. Its setting here keeps the old name: `launcher = "superset"`. Skein works through
the app's own `superset` command, so have Paradev running and that command on your `PATH`.

Paradev keeps workspaces in projects, and Skein looks for one with your fleet's name. Make it once, from
a clone of the repository:

```bash
superset projects create --local --name acme --import ~/code/shop
```

To use a project with another name, give its name or its id in `skein.toml`. Where two projects have the same name,
only the id will do (`superset projects list --local`):

```toml
[superset]
project = "shop"
```

Each agent's workspace is then called `acme-builder`, `acme-reviewer` and so on, and carries the tag
`skein:acme`. A workspace you made yourself is never closed, even with that name or tag.

## The Orca launcher

`launcher = "orca"`, in `skein.toml` or in a kind's or an agent's file, runs each agent as a
terminal in [Orca](https://github.com/stablyai/orca), the desktop app, through Orca's own
`orca` command. Two things are yours to do first, and skein does neither for you:

- **Start Orca.** skein opens no app. While Orca is closed or does not answer, its agents are
  unread, never gone, and nothing is started in their place.
- **Tell Orca about each repo**, once: `orca repo add --path <the repo's main clone>`. That
  covers the agents' worktrees too. A start in a repo Orca does not know is refused and names
  the command.

skein keeps a record of each terminal it makes: Orca's handle, the terminal's incarnation, its
process and when that process started. A terminal that does not match all of them is yours,
whatever its title and folder say. It is listed as outside, and never typed into or closed.

Orca gives a new terminal the environment Orca was started in, so skein writes each start's
own as a small file in its state folder that only your account can read. The file removes itself
before the agent runs, so a tab Orca brings back later finds nothing to run and no agent runs
twice. A value that reads as a secret refuses the start.

What it can't do:

- **Outlive a restart of the machine, or of Orca's terminal host.** Closing Orca's server left
  the terminals running, and they were there when it came back. The host is the process
  that holds them, and when it ends they end. skein asks Orca about the host before each start,
  and refuses where a new terminal would not be kept.
- **Say which terminals are a fleet's.** Orca has no label for it, so every terminal skein has
  no record of is listed as outside in every fleet.
- **Say after a lost answer whether the agent runs.** The start then says it may be running, and
  to look in Orca before you start it again.
- **On Windows, start with a very long line.** The start file is one for `cmd`, which reads 8,191
  characters a line, and a start with a longer command or variable is refused.

We have run two agents in it for four minutes, which is not a long time. That was on Windows, with
Orca 1.4.259 and its server without the window: they started, took notes, were paused and resumed
their conversations, and no second copy ran when we ended Orca's server, or its terminal host,
under them.

On Linux we ran three agents once under Orca 1.4.328's server on a hosted runner, with a stand-in
in Claude's place: they started, a note was posted, one stopped after its stand-down and resumed
its conversation, and a restart of the server, or of everything Orca ran, left one copy of each.
There the server's own process holds each shell under the terminal host, and a tab comes back from
a restart with no shell, which the next start closes.

On macOS the start file is one for `sh`, tested by itself and never yet inside Orca. An update of
Orca, and what closing its window does to a running agent, we have not seen. Reading a pane and
pressing Enter in it, which a relink does, we have not tried against a real Orca either.

**After a restart**, Orca brings its tabs back. We ended its window and its terminal host together,
twice. An agent someone had typed into a tab by hand was running again within seconds, and later
ran twice. An agent skein started came back as an empty shell and nothing more, because Orca is
never told an agent is there. A start looks at the agent's old tab first, known by the tab and leaf
ids Orca gave when skein made it:

- Nobody used it: it is closed. That is a plain shell which runs nothing and last printed within
  5 seconds of its birth. Whatever someone types there is printed, so even a half typed line keeps
  the tab. A pane someone split off beside it stays.
- Someone uses it, or used it: it stays, the agent starts beside it, and the start's line names it
  and why.
- The agent's own program runs in it, or that can't be told, as with `wsl.exe`: the start is
  refused, naming the tab. Close it yourself and start again.

We have seen the first of these in Orca itself, on Windows, with plain shells: two old tabs closed,
a split pane and a used tab left. One case skein can't close: Orca lists no tab until its workspace
has been opened since the restart, so an old one may still turn up, empty. The first start after
someone opened it closes it.

## A repo's git hooks

A push from an agent's worktree runs the hooks its repo holds on origin's default branch,
armed once in the repo's main clone by hatch (`hatch hook arm`), so no branch checked out changes them. Without a setting, skein arms `hooks/` or
`.githooks/`, the first the default branch holds. A repo says otherwise in `skein.toml`:

```
# skein.toml
[repos."acme/shop"]
hooks = "ci/git-hooks"   # a folder of the repo; or lefthook, husky, pre-commit, overcommit; or "none"
```

A hook manager's name is read and reported, never run: skein runs no `npm install` and no
manager's install. `skein fleet start` plans the arm ahead of a repo's first start. Each round, with a start
or without, reads whether the clone is still armed and arms it again where hatch says it is not,
as after a bump of the pinned hatch on that branch. hatch's answer is kept per commit of origin's
default branch, so `hatch hook armed` runs once a repo each time the branch moves, as the clone's
`tools/hatch.mod` pins it (`go tool`), or hatch on PATH where the repo pins none; a refusal or a
failed arm is kept too, said each round and not tried again until the branch moves, and a missing
hatch is asked about each round. Where git runs the clone's hooks from is read every round.
`rearm = false` in the repo's table arms it only ahead of a start. `skein fleet check` and `doctor` run
`hatch hook armed` and are red, naming the agents, for a clone whose pushes run none of its
hooks; `skein agent` says the same from git's config alone. A machine without hatch is a warning
and a red line in `doctor`, never a refused start.

A hook or test of a repo that runs `git init` under the `GIT_DIR` a push hands its hooks can write
`core.bare = true` into the repo's main clone, which then fails every phase read. skein does not
scrub the hooks' environment, which git runs from a copy it does not wrap, and a hook that needs
`GIT_DIR` would break: a repo's own gate tests drop `GIT_*`. skein detects it instead: the phase
read, `skein agent` and `doctor` name the clone, `skein fleet start -n` shows the repair, and each round sets the key
back to false, never while another git holds the clone's `config.lock`.

A push's pre-push gate runs in the pushing process, so the Bash hook sees only `git push`. A
repo's gate may take a slot itself, as skein's does: where machine.toml declares a job named
`push`, its push hook waits for a slot of it, from any shell, and a push already inside
`skein job push` takes no second one. For a gate that takes none, a machine that wants pushes held to its cores names them in a
job of machine.toml:

```
# ~/.config/skein/machine.toml
[jobs.push]
slots = 2
cores = 4
commands = ["Bash(git push)", "Bash(git push *)"]
env = { GOMAXPROCS = "${SKEIN_CORES}", GOFLAGS = "${GOFLAGS} -p=${SKEIN_CORES}" }
```

An agent's `git push`, after a `cd` or a `VAR=value` too, is then refused with the line to run
it as, `skein job push -- git push …`, which waits its turn, says what it waits for, and hands
the push its `cores` as `SKEIN_CORES`, and nothing else of skein's own. The job's `env` table sets
what else the run's environment holds, each `${NAME}` in a value read from the environment the run
is given, `SKEIN_CORES` the job's: above, go's GOMAXPROCS and `-p` are the job's cores, after
whatever GOFLAGS the caller had. skein names no tool's variable itself, so a job's tools take the
cores only as its `env` tells them; `SKEIN_CORES` is skein job's and the table cannot
set it. `TMPDIR`, `TMP` and `TEMP` in it, and any of skein job's names in small letters, are ignored: each run keeps the
values skein job gives it, and `skein doctor` and `skein fleet check` name the line. The gate inherits them all, so a gate that sizes its workers from `SKEIN_CORES` runs at
most `slots` x `cores` workers across every push. `Bash(git push*)` would also hold `git pushd`. A gate that takes a slot of its own, as
skein's full push takes `check`, holds the push's slot while it waits for its own. The run is also told the slot it holds, as `SKEIN_JOB`, which the table cannot set either. A push from a
person's shell passes no Bash hook, and takes a slot only where the repo's gate does.

How much the push hook runs is the machine's too, for a repo whose gate reads it (skein's own
does). A machine that carries the load keeps every branch member; one that can't runs only the
checks that start no compiler, and leaves the others to the hosted run, which proves each tree once:

```
# ~/.config/skein/machine.toml
[push]
gate = "light"   # or "full", the default: every member a branch push runs
# hosted = ["new-tests", "repo-checks", "os-files"]   # what light leaves out; unset, every member that compiles
```

`light` leaves out the members `gate/members.yaml` marks `compiles: true` (in skein's repo the
repo's own tests, the changed tests, the systems' go list and lint's type-check), and the hook's
summary names them as `left to hosted CI`. `hosted` narrows that to the ones it names, so a
machine can put lint back; it names only members marked `compiles`, and only under `light`.
`SKEIN_PUSH_GATE=light` or `=full` in a push's environment stands for the setting for that push.
The setting is read only by a branch push the hook runs: the push to main, a `v*` tag and a
member run by hand (`task new-tests`) run in full whatever it says. A setting that can't be read,
or a skip check that fails, leaves every member marked `compiles` to the hosted run, and the
summary says why. A light push starts no compiler, so a machine
that queues its pushes behind one lock while they compile need not queue them.

A job's rules are glob patterns, and one can catch more than its author meant: `Bash(npm run
gates*)` also holds `gates:fast`. To see what each rule catches, name the lines your agents run
as a job's `examples`:

```
[jobs.heavy-test]
slots = 1
commands = ["Bash(npm run gates*)"]
examples = ["npm run gates", "npm run gates:fast", "make race"]
```

`skein fleet check` and `doctor` then list, per job, which of every job's examples its commands catch, and
warn of a rule that catches more than one, of an example two jobs catch and of one that looks
like a gate that no job catches. Only these lines are tested: skein reads no tool's file, a
package.json or a Makefile, to find them. With no examples, nothing is listed.

A command that takes its slot itself, through a `skein job` of its own, must not be wrapped in
another: the wrapper holds a slot while the run inside it waits for one. And a run of seconds need not
wait at all. skein knows no tool, so the job says which are which, by the same rules:

```
[jobs.heavy-test]
slots        = 1
commands     = ["Bash(npm run *)", "Bash(npm test *)"]
except       = ["Bash(npm run lint)"]      # needs no slot: no wrapper is asked for
own          = ["Bash(npm run verify *)"]  # takes its slot itself: runs bare, refused wrapped
quick        = ["Bash(npm test *)"]        # skein job runs it at once, with no slot
quick_except = ["Bash(npm *--all*)"]       # of those, the ones that wait in the queue
```

`own` holds for every job, whichever one names it. A leading `*` reaches into the program's name and no
further, so a rule about an argument starts with the program: `Bash(npm *--all*)`, not `Bash(*--all*)`.
`quick` reads one simple command; a chain waits in the queue, and so does a run that proves a tier.
Where a wrapped command turns out to take its slot itself, the `skein job` inside it runs at once in the slot
its wrapper holds. Where no `own` names the command, that run says which line to add, and `doctor` says it for
30 days after, or until the line is there; before such a run nothing can tell. `quick_packages`, the count of packages a `go test` might name, is still read in v0.6
where `quick` is unset, with a warning from `check` and `doctor`, and is refused from v0.7.

## A job's memory, and its caller

A free slot does not mean there is room in memory. A run also waits while less memory is free than
it needs, and says so in one line: `waits for memory: 3.1 GB free, needs 5.0`. What a run needs is the most
memory the job's last five runs of the past week used on this machine, or the size you give:

```
# ~/.config/skein/machine.toml
[jobs.heavy-test]
slots  = 2
memory = "5G"   # what a run needs free before it starts; unset, what its last runs used
```

A job with no size and no runs kept does not wait on memory. Nor does a run started inside another
job's run, a `quick` run, or any run while no other holds a slot of any job, so one always goes. A run
that took its slot in the last 2 minutes counts at its whole need, since it has not used it yet. Runs
that wait for memory go in turn, so small ones do not keep a big one waiting. Free memory is what the
system says is available, and on macOS, while its memory pressure is normal, the inactive memory it
takes back first. Where it can't be read, the run goes and `skein job` says so. Where what the last runs
used can't be read, `skein job` says so once and waits only for the sizes machine.toml gives.

A run ends with the process that started it. When a shell or an agent's background task that started
`skein job` is gone, the command and everything it started are ended within a few seconds, and
the slot is free. `skein job NAME --detach -- CMD` starts a run that goes on without its caller. A
`skein job` that is itself killed outright (`kill -9`) can't end its command, which then runs on.

## A job's signals

On macOS and Linux a command run by `skein job`, and everything it starts, can signal only the
processes of its own run. A signal to any other process fails with "operation not permitted", so a test that
kills by a wrong number ends nothing of yours. This is for accidents, not for a program you do not
trust: the command can still ask launchd or a daemon to act, and an agent can edit machine.toml.

Where macOS can't hold a command to that, `skein job` does not run it. It ends refused and says
why. A Linux that gives no block (it takes Landlock ABI 6, Linux 6.12, or a kernel with the same
fixes) runs the job unheld, and `skein job` says so in one line. `doctor` says either before any
job runs. Windows has no block, and `skein job` says so.

Two kinds of program do not work inside such a run on macOS, which refuses them there: one that
starts a sandbox of its own, and one that runs as another user, `ps` and `sudo` among them. On
Linux a program that would run as another user, `sudo` among them, runs without that right. A run
that ends red says so in its last line. `SKEIN_JOB_CONFINED=1` in the command's environment says it is
inside one.

A job whose commands have to signal other processes, a restart or a deploy, opts out:

```
# ~/.config/skein/machine.toml
[jobs.restart]
slots = 1
signals_outside = true   # its commands can signal any process of yours
```

`skein fleet check`, `doctor` and `skein job` name each job that opts out. A command's own flags can't.

On Linux and Windows skein does not do this yet. The command runs as it always has, and `skein job`
says `this run is not confined, it can signal any process of yours` with why. A job that opts out
says the same. The reason is also in the slot (`skein job --json`) and in the run's `job taken`
line in the history, as `unconfined`.

## A repo's setup step

A repo whose worktrees each need a command run before work starts (an install) says so in
`skein.toml`:

```
# skein.toml
[repos."acme/shop".setup]
run    = ["make", "deps"]            # the command, the project's own
job    = "build"                     # the machine.toml job whose slot it takes
when   = ["create", "change"]        # in a new worktree, and when inputs change
inputs = ["deps.lock"]               # the files whose change runs it again
env    = { DEPS_STORE = "/srv/deps" } # set for the command
```

`skein fleet check` refuses a step whose `skein agent run`, `job` or `when` is empty, a `when` other than `create` and
`change`, `change` with no `inputs`, an input that is not inside the repo (relative, clean, no
`..`), and an `env` name a shell would not take, each naming its line. Every program word is the
roster's: skein names none.

The step is due in a worktree it has never run in, after a run that failed, and, with `change`, once
the hash of the system and processor skein was built for and the inputs (each one's path, size and
bytes, in the order listed) differs from its last run's. That hash, when the run ended and its exit
code are all skein records, in the agent's folder in skein's state. `skein warm`, in an agent's
worktree, says whether the step is due and why, runs it there under `skein job <job>`, with `env`
set, and records the run; `--dry-run` only says it. `--again` runs it whether it is due or not.
While it is due, the agent's brief says so in its `setup` line, with what `skein warm` would
run.

With `create`, the start that makes an agent's worktree runs the step itself: the plan says so on
the start's line, and once the session is started the step runs beside it, as `skein warm`
in a tmux window of the session's own, so the session never waits on the job's slot or the step.
Until the run ends, the brief's `setup` line says it is running and since when, and `skein warm`
refuses a second run (`--again` runs one anyway, should the first have died). A launcher
that runs nothing beside a session (Superset) says so on the start's line, and the brief says the
step is due.

A run that fails is recorded with its job and when it ended, `build@2026-12-12T22:00:00Z`, the
same as the history's `job taken` line for it. skein tells the agent and its lead at once, a note to
each, and holds the agent's next start: the setup check, the last of a start's checks, queues it
with `setup failed:`, the run, the worktree, and that a person runs `skein warm` there to
free it. A run that ends 0 frees it.

skein keeps no cache, install or store of its own, and copies nothing between worktrees. A repo
that wants one shared across them names it in `env`: a package manager's store (pnpm's
`store-dir`), or `GOCACHE`. Every session skein starts also carries `SKEIN_CACHE_DIR`,
a folder of the agent's own in skein's state, beside its scratch, made at the start and cleared by
nothing, for a tool's cache (`--cache-location "$SKEIN_CACHE_DIR/lint"`); the layout inside it is
the repo's.

## Notices

An agent's notes to its lead, and to whoever pushed a CI run it waits on, go out as they come,
once per episode. A person is told only by a route: who is told what, through which channel and
when is the roster's to say, in `skein.toml`, and with no route nothing is sent to the address
in machine.toml's `[notify]`. `skein fleet start -n` and `doctor` say so. `skein fleet check` reads the routes and refuses
a mistake at its line.

```
# skein.toml
[notify]
operator = "none"         # tells no person: plan and doctor stop asking for a channel
digest = "30m"            # info notices held this long, then sent as one
quiet  = "22:00-07:00"    # local time; inside it only the urgent kinds go at once
urgent = ["ask", "approval"]   # the default

[[notify.route]]          # the routes for a kind are its steps, in this order
kinds    = ["ask", "approval"]   # of info, ask and approval
to       = "lead"         # operator, lead (the agent's own) or an agent of the roster
channels = ["inbox"]      # inbox for an agent, push for operator
escalate = "20m"          # still open after this, the next route for the kind takes it

[[notify.route]]
kinds    = ["ask", "approval"]
to       = "operator"
channels = ["push"]

[notify.channel.push]
content = "pointer"       # full, redacted, hash or pointer: how much of a notice leaves
```

A turn that ended while Claude still runs background tasks, a shell running a gate or a subagent
writing its records, reads `working`, with the note `its background task runs` or `3 background
tasks run`: Claude's own count at the turn's end. It stays `working` while the session or its
subagents did something in the last 30 minutes; past that it reads `idle` from that last event, so
a watcher or a server left running in the background does not keep an agent working for good. An
idle agent's idle time, which the idle stand-down and what its lead is told count, runs from its
last turn's end, or a tool event after it, as its hook events say.

A turn the account's usage limit ended reads `idle`, with the note `limit, until 14:40Z`: the
latest reset of the account's full windows, as the switcher read it, or `limit, reset unread`
where it read no full window. Until then skein tells no one of it as stalled and the idle
stand-down leaves it be. Once `limit_resume_after` has passed the reset, skein posts the agent one
note telling it to carry on, never to a person; a reset never read gets none, and the agent stays
limited. A turn that ended on any other API error is continued: once `turn_retry_gap` has passed,
skein posts the agent a note telling it to continue, one for each failed turn and never to a
person. After `turn_retries` failed turns in a row, skein stops continuing it and tells its lead
once:

```
# machine.toml
[notify]
turn_retry_gap = "2m"   # the default
turn_retries   = 3      # the default; 0 continues none
limit_resume_after = "5m"  # the default: the wait past a limit's reset
```

`operator = "none"` is a fleet that tells no person: `skein fleet start -n` and `doctor` say nothing of a
missing channel or route to a person, `skein fleet check` refuses a route with `to = "operator"`, and `config
show` and each agent's brief say `notices to a person: none, by skein.toml`.

A notice to you that can't be sent is said by `skein agent` and `skein doctor`, from
the first failure until one is delivered again: how many, since when, the last try and what it
said, and when skein tries again. A notice whose ask has closed is not tried again, but it still
counts until one is delivered. Where the Engine does not answer, they say whether notices reach you is unread.

With no route for a kind, no one is told of it. An ask is told once on each channel at each
step, and an answered ask takes no later step. Each notice sent is a row in the fleet's
database.

In a state nobody watches (`unattended = true` in its `[states.<name>]`), a notice goes to its
lead as ever, and a step to a person is cut instead of sent: its row stays, in the state `cut`,
counted as its step, and goes if its ask is still open once the state is attended again. `tell`
names the kinds a person is still sent then; it is empty by default, and `skein fleet check` refuses a kind
that is not info, ask or approval and a `tell` on a state that is not unattended.

A question that reaches the lead then says how to decide it: `skein agent send <asker> "<answer>"
--decides <ask>`, with `--opinion <agent>` when another agent's view decided it. The
answer goes to the asker as any note does, and the fleet's database keeps it as the question's
decision, with who answered, when it was asked and decided, the answer's digest and whose opinion
it took, and a line in the history. `skein fleet report` puts what was decided first, then the questions
still cut or recorded with no answer, each with the `--decides` key that answers it.

A question an agent asks a person with AskUserQuestion is not left waiting at the dialog. In an
unattended state, a question from an agent `ask` names, or from one that reports to no one, is
recorded instead: the agent is told to carry on with its own default, its lead gets the
question with the line that decides it, the record keeps it, and a person gets it only where
`tell` lists asks. An agent `ask` leaves out that has a lead is told to send its question up the
ladder. `ask_mode = "block"` on the state, or in an agent's or a kind's file, lets a question
from an agent `ask` names wait for a person instead; an agent's or kind's `ask_mode` wins over
the state's, and `record` is the default. Where the question can't be recorded, it waits, so it
is never lost. `skein fleet report` adds the minutes sessions sat blocked on a person, per phase and
config version, and a question still waiting is unread there, never 0 minutes.

A turn that ends on a call a permission rule or the auto mode classifier refused is said too.
`skein agent` adds "its last call was refused" to the agent's row, with the time, the tool and
the rule, until a tool runs, and the agent's lead is told once. A refusal by a hook or a person
is not counted. skein keeps no shell command of a step or a permission dialog, only the tool,
so a note about a wait on a shell call names the tool alone.

```
# skein.toml
[phase]                         # the file on acme/hq's default branch that names the live phase
repo = "acme/hq"
file = "phase.json"

[states.night]
unattended = true
ask        = ["hub"]
tell       = ["approval"]   # an approval still reaches a person at night
ask_mode   = "record"       # the default: the hub's question is recorded and it goes on
```

Where the phase holds a repo, skein's gate refuses an agent's push to it.

## What proves a tree

An e2e agent's train line in the run logs proves a tree when it holds every tier the fleet owes,
which `[runs]` names:

```
# skein.toml
[runs]
repo  = "acme/hq"
tiers = ["unit", "race", "vuln=reused", "browser=unreached"]
```

Each is the tier's key on the line, whose value must be its seconds (`race=88`), or, for one written
`key=word`, its seconds or that word. A line short of one, or with any other value, proves nothing, and with no
`tiers` no train line proves a tree: `skein proven` says so, a push that `land_requires` holds is
refused, and `check`, `status` and `doctor` say which line to add. `on`, `start`, `end`, `bin` and `load` are the line's own and no tier. The tiers are the
fleet's, so a team's `runs` takes none.

## What the record keeps

The detail of what a session did, its events, tool calls, API calls, steps and cost lines, and
the large payloads its events carry, is kept `keep_days` days, 30 when unset; the facts of a run
(sessions, starts, totals, decisions, messages, outcomes and the rest) and the history are never
aged out. A fleet's database takes `keep_days` under `[record]` in its `skein.toml`, and
otherwise `keep_days` under `[store]` in machine.toml:

```
# skein.toml
[record]
keep_days        = 30
edge_ok_days     = 2    # skein's successful outside calls, row by row
edge_failed_days = 30   # its failed ones

# machine.toml
[store]
keep_days        = 30     # each fleet whose skein.toml sets none
sweep_every      = "24h"  # a duration of 1h or more
edge_ok_days     = 2      # the machine's database, and each fleet whose skein.toml sets none
edge_failed_days = 30
max_size         = "256M"  # each fleet's database; "unlimited" (or "0") sets no limit
machine_max_size = "512M"  # the machine's database
memory           = "512M"  # each fleet's database while the Engine holds it open; unset, twice its file (96M to 1G)
machine_memory   = "1G"    # the machine's database; unset, twice its file (128M to 1G)
threads          = 1       # each database's threads

[inbox]
note_keep_days = 7   # a long note's file, after its delivery
```

`skein-engine` sweeps each owned fleet's database at its start and once every `sweep_every`: it
deletes the detail older than `keep_days` of each session whose total Claude has written, and of
none, keeps a row a kept decision or message points at, then deletes each large payload (the
`content` table) that no remaining event and no line of the history names, and writes one line there,
`swept`, per table, with the cut-off, the count, the rows kept for a session with no total yet,
and the setting and its file's version that set the rule. Then it checkpoints, which frees the
deleted rows' blocks inside the file but leaves the file as big as it was. A long note's file goes `note_keep_days` after
the last note naming it was taken.

The Engine reads these settings, and `[backup]`, from the files every minute and keeps what they say
in the machine's database, a row for each database, which is where the sweep and the scheduled backup
read them; both begin once the Engine has checked the rows against the files. While a file can't be
read, its databases are not swept, and for machine.toml no scheduled backup is made: the Engine's log
says why once, and both go on within two minutes of the file being put right.

skein's own outside calls (the edges `doctor --edges` reads) are kept row by row `edge_ok_days`
when they succeeded and `edge_failed_days` when they failed, in the machine's database and in each
fleet's. Before a day of them goes, the sweep rolls it up: one row a kind, outcome and reason,
with the count of calls, the failures and the median and 99th percentile of a call's time, kept for
good, so an old day reads as its calls, never as none. A parser's checkpoint is kept only for a
file read in the last `edge_ok_days`; a file that grows after its checkpoint went is read again
from its start. Every table's rule, one line each, is `internal/database/store/keeping.go`.
`keep_days`, `edge_ok_days` or `edge_failed_days` = 0 keeps those rows for good, an age limit of
none; `skein fleet check` refuses any of them under 0, a `note_keep_days` under 1 and a `sweep_every` under an
hour, naming the key.

A database also has a size limit, whichever comes first: `max_size` for each fleet's, 256M when
unset, and `machine_max_size` for the machine's, 512M when unset, each a size like `256M` or
`1G`. A sweep that finds a database's file past its limit deletes its oldest rows, a step at a
time, each step keeping half as far back as the one before, until the rows it holds (DuckDB's
used blocks, which fall as soon as a delete is checkpointed) are under the limit. skein's own
outside calls go first, oldest first and to the hour, with no day's rollup of what goes (the days
already rolled up stay); in a fleet's database its oldest detail follows only where the calls were
not enough, under the same rules as the age limit, a `swept` line per table naming "the size
limit". The compaction after the sweep gives the file's space back, whatever share of the file
is free, where a sweep of the age limit alone waits for a quarter. A file past its limit whose
rows are already under it, its free blocks all that keeps it past, is compacted the same way at
the sweep, though the sweep deleted nothing. Rows a sweep may not delete,
a session's with no total yet and the last hour's, stay, and the Engine's log says so. `"unlimited"`
or `"0"` sets no size limit; `skein fleet check` refuses any other value that is not a size, naming the key,
and prints each database's limits as it read them, `unlimited` where one is off.

While `skein-database` holds a database open, DuckDB is held to a share of the machine: `memory` for
each fleet's database, `machine_memory` for the machine's, and `threads`, 1 when unset, for each.
DuckDB's async threads, four a core in each open database by its own default, are off.
On Linux, DuckDB's allocator gives freed memory back to the system by a thread of its own, so a fleet
that went quiet does not keep it until the next statement.
Unset, a bound fits the database's file as it opens: twice the file's size, never under
96M for a fleet's or 128M for the machine's, and never over 1G, so a fleet with three weeks of
history gets the room its reads need without a line in machine.toml. A bound that is set is held
as set, whatever the file's size. DuckDB caches the file's blocks up to its bound and gives them
back under it, so the bound is what an open database may hold, not what it takes. After a read of most of the file
(the history at a fleet's first round, a sweep, a backup, a compaction) `skein-database` closes the
file and opens it again where that read left over 32M of blocks, which takes some tens of
milliseconds and gives them all back. It does so only at a moment when no statement runs, and where
there is none it tries again at the next round. Where the file does not open again, after this or
after a compaction, the next request for it tries once more, at most once a second, and until one
works each request is refused with the reason, which `skein doctor` and `skein-database`'s log name
too. The Engine keeps a write that met it and sends it again. Where DuckDB never finished closing
the file, `skein-database` ends, with the reason in its log, and the Engine starts it again. The Engine reads
these as it starts `skein-database`, the program that opens them, so a change takes effect at the next `skein engine restart`, which ends both programs and starts them again. `skein fleet check` refuses a bound under 64M, which a fleet's whole history
did not fit in, and a thread count outside 1 to 64, naming the key.

A sweep that deleted rows, or that found the file past its size limit, is followed by a compaction, which gives that space back to the disk, in
the machine's database and in each fleet's. A
fresh copy of the file takes its place once a quarter or more of its blocks are free, and only when
the disk holds the copy twice over. The copy is made while the database goes on taking writes: the
database writes what it holds to a folder beside its file, and a second DuckDB reads it into the copy
with up to 256 MiB of memory of its own, only while the copy is made, so a primary key's index, which
DuckDB builds in memory, never takes the database's own memory limit. Where the copy does not fit
that, as one of millions of rows may not, it is begun again with up to 1 GiB. A table with values over 4 KiB is
written to that folder about 8 MiB of its rows at a time, so it fits that limit too. A backup is made the same way, and
one backup or compaction runs at a time, so together they never take more than that 1 GiB. Then,
for at most 150 ms, writes and reads wait while what was written during the copy is added to it, the
two are checked table by table, and the copy is put in the file's place. A compaction that would take
longer, or that fails anywhere before the swap, removes its copy and leaves the file as it was. The
fleet's history gets one line, `compacted`, with the file's bytes before and after, or why it did not
run. `skein engine` shows a compaction under way as a job, with what it is doing and since when.

`anchor` sends the head of this machine's [chain of the history](ledger-chain.md#anchors) somewhere
skein cannot rewrite it:

```
# skein.toml
[record]
anchor = { to = "https://tsa.example.com/stamp", every = "1h" }
```

`to` is a time stamp service (RFC 3161) at an http or https address with no user, password or
query, or the full path of a folder each receipt is written to once. `every` is an hour when
unset. Unset, nothing is sent. The chain skein-engine keeps gets a line for each action skein
records, so a head stands for every line before it.

## Permissions

Eight keys are Claude's own and are written in its block, `[runtime.claude]`, at the top of
`skein.toml`, `kinds/<kind>.toml` or `agents/<name>.toml`: `permission_mode`,
`cross_session_inbound`, `remote_control`, `chrome`, `plugins`, `plugins_enabled`,
`skills_enabled` and `claude_ai_skills`. Set anywhere else, they are refused at their line. A table runs to the next one, so the block goes after a file's other keys:

```
# kinds/builder.toml
allow = ["Bash(make check)"]

[runtime.claude]
permission_mode = "acceptEdits"
```

`plugins_enabled = ["name@marketplace", ...]` is the plugins a session loads, an allow-list,
the narrowest level that sets it winning. skein writes each named plugin on and every other
plugin Claude knows off, in the session's settings: the ones installed in its config home, and
the ones the home's settings and the worktree's `.claude` settings name. `[]` turns every one
off, and unset leaves the home's own. Where those files can't be read, the start writes no
plugin list and says so; a misspelling of the key is refused, since it guards what runs in a
session.

`skills_enabled = ["review", ...]` is the skills of the config home's `skills` folder a session
lists, an allow-list as `plugins_enabled` is: skein writes each named skill `"on"` and every other
one the folder holds `"off"` in Claude's `skillOverrides`, in the session's settings, which takes
a skill out of what the session is told. A plugin's own skills are its plugin's, cut by
`plugins_enabled`. `[]` turns every one off, and unset leaves the home's own. Where the folder
can't be read, the start writes no skill list and says so.

`skein agent brief <agent> --size` shows what a start puts in the agent's context before any work, part
by part: skein's brief and skills, the plugins and the config home's skills, and Claude's own tool
definitions and system prompt. Each is in tokens, estimated as its bytes over `[brief]
chars_per_token` in `skein.toml` (4 unset), and each is read twice: before the roster's cuts and
after them, as the agent starts. A part skein can't read, Claude's own two always among them, says
unread, never 0, and the total says the start context is more than it counts. It names the keys
that would cut what is on, and it only reads.

`[brief] max_chars` in `skein.toml` caps skein's own brief: 9500 unset, today's cap, and from 2000
to 9500 when set. Past the cap the instructions are cut, and each cut names the file a session
reads for the rest. `skein agent brief --size` lists what the cap cut.

`claude_ai_skills = false` keeps the skills the account syncs from claude.ai out of a session:
skein writes Claude's own `syncClaudeAiSkills = false` in the session's settings, which blocks
and hides them for that session alone and moves nothing. The narrowest level that sets it wins.
Unset leaves Claude's own, and so does `true`, since Claude honours only false. A misspelling of
the key is refused.

An agent runs in the permission mode its files set (`permission_mode`), and the allow rules
they set (`allow = [...]`) are what runs without asking. A command no rule allows is a
permission prompt. In an unattended state that prompt is refused before it shows, through
Claude's own `PermissionRequest` hook: the agent is told which call nobody is here to approve
and to take another route or tell its lead with `skein agent send`, and the refusal is recorded with
the call. A state that can't be read refuses it too, since it may be unattended. In an
attended state, or with no phases, the prompt waits for its person as Claude shows it, and
the agent's lead is told what it waits on: the call itself, `permission prompt for Bash: git
add -A`, not the tool alone. `skein agent` names it too: `waiting on you, permission prompt;
it asks for Bash: git add -A`.
`skein agent show <agent>` prints the rules an agent gets, and the file and line each came
from.

In `bypassPermissions` nothing prompts and the allow rules have no effect. Deny rules and
skein's own `PreToolUse` guards still hold, and `skein fleet start -n` and `skein doctor` name each
agent that runs in the mode. Claude's
[permission modes](https://code.claude.com/docs/en/permission-modes) page says to use it only
in isolated environments.

A plain deny is Claude's own glob, read over the whole command line from its start. A deny with a
flag between wildcards, such as `Bash(git push * --no-verify*)`, also refuses a command that only
quotes the flag, or that has the same flag in a command chained after it. `skein fleet check` warns on
each one and prints the `[rules]` table to put in its place: skein's gate matches a `[rules]` deny
against each command's own words, so it catches the flag however it is spelled and nothing else.

One deny is enough for a command, whatever runs it. skein's hook reads the command inside
`skein job … --`, `sh -c`, `env`, `nice`, `nohup`, `timeout`, `time`, `command`, `exec`, `sudo`,
`xargs` and `find -exec`, in a script the line itself writes to a shell (`echo … | bash`, a
heredoc), and behind a variable the line sets (`G=go; $G vet ./...`). A command that is only
quoted, as in a note or a commit message, passes. What a file or another program holds is not in
the line, so `bash run.sh` and `curl … | sh` are matched by their own words alone.

A deny rule on a skein command's name from before 0.6 still holds: skein adds the same rule on the
names the command has now, in what Claude is started with, in the hook's answer and for a `[rules]`
line. An allow rule gains nothing. `skein fleet check` names both, and `skein fleet start -n` each
deny, with the file and line to change
([commands.md](./commands.md#names-06-changed)). A deny whose `*` also holds a command 0.6 has, such as
`Bash(skein *park*)`, stays, and what skein prints goes beside it; once it is there, check is quiet.
One old name can be two commands now, or two old names one, and a deny then holds more than it
did ([commands.md](./commands.md#names-06-changed) has the example). A deny of the old status command holds the list
`skein agent` gives with any flags by skein's hook, and never `skein agent --json send`.
Claude's own list holds it bare or with `--json` or `--unmanaged` alone, and misses
`skein agent --fleet acme`, which only the hook refuses.
Only `Bash` and `PowerShell` rules are read as commands.

Deny, gate and heavy-job rules read a program by its command name.

`skein doctor` also prints the roster's policy floor: Claude's managed settings file
(`allowManagedHooksOnly`, telemetry locked off, and `bypassPermissions` disabled unless an
agent of the roster runs in it) and the admin location it goes to. That file sets policy for
every Claude session on the machine, so skein writes it only on a machine whose
`machine.toml` says so:

```
# ~/.config/skein/machine.toml
[floor]
write = true    # fleet init and fleet start write the managed file; missing or false writes nothing
```

Without the key `skein fleet init`, and the dry run of `skein fleet start`, say what skein would
write and where, and a person installs the file as admin. With it, `skein fleet init` writes the file where you can already write its
folder, and so does a person's `skein fleet start` while it is missing or differs. Where
you can't, neither writes anything: each names the path and leaves it to a person with admin
rights. skein never asks for sudo and never changes a folder's rights.

A lead whose team's run log lives in another repo writes it from its own worktree, and each
of those commands needs a rule. For a lead in `acme/shop` whose team's log is in
`acme/hq`:

```
# agents/shop-lead.toml: its team's run log is in acme/hq's main clone
add_dirs = ["repos/acme/hq"]                 # relative to home: reading the log
allow = [
  "Bash(git -C ../../repos/acme/hq *)",      # pull, add, commit and push the log line
  "Bash(head ../../repos/acme/hq/*)",
  "Bash(git log @{u}..*)",                      # what is not pushed yet
]
```

A rule matches the command's text, so `git -C /full/path` needs a rule of its own.

**Sessions in different permission modes.** Claude holds a message between sessions in
different mode classes (bypassing and prompting) until a person approves it. A team under a
hub in the other class sets `cross_session_inbound = "accept"`, which skein writes into each
agent's settings; `skein fleet start -n` and `skein doctor` warn while it is missing. See Claude's
[cross-session messaging](https://code.claude.com/docs/en/cross-session-messaging#control-inbound-messages).

## `[forge]` share and cache (machine.toml)

An agent's `gh` is skein's link, which counts its calls, since every fleet on a machine shares one
GitHub quota an hour.

```toml
[forge]
share = 500   # calls an agent makes in an hour before the next is refused; 0 is no bound
cache = "1m"  # how long `gh api` keeps a read's answer; "0" is no cache
```

Unset, each is the value above. What asks GitHub nothing is never counted or refused: `auth token`,
`auth git-credential`, `config`, `alias`, `completion`, `help`, `version` and any `--help` or
`--version`. Past `cache`, a `gh api` read an agent makes again is asked by the version of its last
answer, which is kept in the agent's own temp folder (`<fleet>/agents/<agent>/tmp/gh-reads` in
skein's state folder), readable by this account alone, for 24 hours at most: the agent's next `gh`
call after that removes it. GitHub answers one
that has not changed without counting it against the hour, though skein's `share` still does. A read
with `--paginate`, `--include` or a template, or a filter that reads the clock, is asked in full.
`gh api --cache 0s` asks GitHub at once. A refusal says when the agent's next call goes through,
`skein fleet show` names an agent past its share, and its lead is told once.

GitHub limits what a login makes (comments, issues, pull requests, reviews) apart from its hour's
calls, so creates can be refused while both quotas show room. `skein doctor` counts the last hour's
REST calls, GraphQL calls and creates of every fleet on the machine (`forge` in `--json`). It counts
the `gh` calls of agents: a person's, skein's own and another machine's are not in it.

An agent's create takes its turn among those of every fleet on the machine, one second after the
last and at most 500 in an hour, the figures GitHub gives. One with no turn within 90 seconds is
refused, naming when the next goes through, and nothing is made.

When GitHub refuses one for its limit, the call waits a minute, as GitHub asks, and sends it again
once, all inside those 90 seconds, and the other fleets' creates wait that minute too. Refused again,
the call fails with GitHub's words and the time to send it after: skein keeps no create to post
later. Only a create that is one request is sent again: a comment, a review, `gh api` with a REST
POST, and an issue or a pull request with its title and text given (or `--fill`) and no label,
reviewer, assignee, milestone or project, which `gh` may add in a second request.

## `[sweep]`

The fleet's loop in the Engine runs a round of the plan whenever something it reads
changes. It follows what the Engine is told rather than polling it, and a
round starts on:
- a line of the history the plan reads (a start, stop, pause, note or queue change,
  but not a round's own line, a guard's answer or a job's slot let go);
- a session's start, end, turn's end or wait;
- the end of an agent's process, by the system's own notice, so a crash or a
  kill no hook tells of is seen at once (an agent whose session recorded no
  process, or a system with no such notice, waits for the safety round);
- a file the roster was read from changing: skein.toml, machine.toml, a
  kind's or an agent's file, or one of the instruction files;
- memory freed while a start waits on it;
- an agent of another fleet on the machine closed, paused or ended, while a
  start waits on the machine cap, memory or the disk, since that room is the
  machine's;
- a held start's time;
- a rule's time coming for an agent with nothing else happening: its
  `idle_timeout`, `restart_after` or restart gap, its pause for a start that
  waits on room, a stall, a held note, a wait on a person, a turn to
  continue, or the end of your focus on it;
- a note an idle agent's hook has not taken a few seconds after it was sent;
- a working agent unheard for `silence_read`.

An agent whose own `skein job` holds or waits for a slot is not idle: no
`idle_timeout` stands it down and no waiting start pauses it, and its idle time
counts from when its last job let its slot go. A job's slots that could not be
read keep it up too, said so.

A round started by one agent's session, process, line in the history or time reads that agent
alone: its session in the launcher, its status and its folder. The rest of
the plan is made from the last read of the whole fleet, and an agent the
plan would start, stop or pause that this round has not read is read first
and the plan made again. The first round, the safety round, a changed file,
freed memory and another fleet's end read the whole
fleet, and so does any round whose last whole read left something unread.
A round that failed, or that could not read Claude's session list, is made
again a minute later, then after twice as long each time, 10 minutes at the
most, until one reads it.

A round starts 5 seconds after the last one ended at the soonest. After a
round that took long the wait is twice as long as it took, 30 seconds at the
most, and what happened meanwhile is one round. A command never waits for it,
and four things end it: a message kept for an agent, a note an idle agent's
hook did not take, an agent paused to resume it with its notes, and a turn
that ends in an agent asked to stand down. `skein engine` says each fleet's wait.

A tool call starts no round. `[sweep]` says how often it runs one anyway,
the safety round, and whether that round starts again an on-demand agent
that went down with its work unfinished. machine.toml's `[engine]
safety_round` sets the safety round for every fleet on the machine (a time
of `"10s"` or more), and `"off"` turns it off. Unset, `[sweep] every`
decides. `skein engine` says which applies.

An agent whose session hung, or whose stop was lost, says nothing. machine.toml's
`[engine] silence_read` is how long a working agent may go unheard before
it is read: `"2m"` unless set, at least `"10s"`, and `"off"` for never. Each
of its events, a tool call among them, puts the read off, and it is read once
a silence, so a long build costs one read.

A round acts on what the events said, so an event that never reached the
Engine leaves an agent looking as it did before. machine.toml's `[engine]
audit_read` is how often a fleet's loop checks for that while a session
lives: `"6h"` unless set, at least `"1m"`, and `"off"` for never. It holds what
the events said of each agent against Claude's own session list. One that
differs is read again a minute later, alone, and if it still differs with no
event between, that is one event missed: `skein engine` counts them by kind
since the loop started (`audit` under `processes` in `--json`), and the
history keeps a line of each, `event missed`. An agent whose turn ended with
background tasks still running is passed over, since Claude lists it as busy.

```toml
[sweep]
every = "1m"           # a round at least this often
restart = true         # start a down on-demand agent with live work again
restart_after = "30m"  # but not sooner than this after its last start
restart_max = 5        # not started again after this many starts that went down by themselves
restart_window = "2h"  # counted over this long, back from the last start
restart_gap = "1m"     # the pause before a second restart, doubled for each after it
feed_for = "5s"        # the longest a round reads the agents' transcripts for
```

| Key | Default | What it does |
| --- | --- | --- |
| `every` | `1m` | The longest the loop goes between rounds when nothing changes. A change to it takes effect at the next round. `skein fleet check` refuses a value that is not a time, or one outside 10s to 1h. |
| `restart` | `true` | A round starts again an on-demand agent that went down with live work: it crashed, or it exited on its own. The start goes through the plan, under every one of R4's checks. |
| `restart_after` | `30m` | The least time from such an agent's last start to its restart. An agent that ends as soon as it starts is not started every round. `skein fleet check` refuses a value that is not a time. |
| `restart_max` | `5` | An agent, on-demand or always-on, that went down by itself after each of its last this many starts in `restart_window` is left off: no round starts it again, its lead is told once, and `skein agent start` naming it starts it. `skein fleet check` refuses a negative count. |
| `restart_window` | `2h` | How far back from an agent's last start its starts are counted. `skein fleet check` refuses a value that is not a time. |
| `feed_for` | `5s` | The longest a round spends reading the agents' transcripts into the fleet's record, which the item budgets and the context warnings are read from. Files are read newest first; what the bound leaves waits for the next round, and status says how many wait. A round lists every transcript only every three minutes; between, it looks at the agents' folders, each live session's transcript, the transcripts written in the last 15 minutes and their subagents' folders, so its cost follows what the agents do, not how much history Claude keeps. A quiet session written again is read at the next full listing. `skein fleet check` refuses a value that is not a time. |
| `restart_gap` | `1m` | The pause before a restart of an agent that went down by itself twice or more in the window, doubled for each further start: 1m, 2m, 4m. The first restart is at once. `skein fleet check` refuses a value that is not a time. |

Live work is a commit or a change in the agent's folder that no remote holds.
Neither its ticket nor an open pull request is live work: a loop's rounds
make no call of the forge, so they read no ticket's state, no pull request and
no CI run (B-722).

The Engine reads an agent's folder after each of its turns, and once more when
it finds the agent down, so a crash in the middle of a turn is seen too. Where
git can't read the folder, it tries three times. It does not read the folder
again while the agent is down. Work you push from that folder by hand is not
seen, so the agent may be started again for it, and neither is work you leave
there by hand. A command goes by what the Engine read since the agent's last
run. Where the Engine read nothing since, or is down, the command reads the
folder itself, at most 8 folders. The plan names each agent whose folder was
not read, and a command a minute later reads others.

An agent stays off when a person or a lead stopped it, paused it or asked it to stand down
since its last start: the next round never undoes a pause. An agent whose live
work could not be read stays off too, and the plan says so. An always-on agent
was already started again whenever it went down. `[sweep]` adds only the
on-demand ones.

Only starts that ended by themselves count toward `restart_max`. A close, a
pause, a stand-down asked for or a session that expired ends the run, and the
count starts again from the next start.

## `[notify]` quiet_after (machine.toml)

An agent idle at its prompt while it holds live work, work in its folder that
no remote holds, is told to its lead once for each idle spell.
`quiet_after` in machine.toml's `[notify]` table says how long it may sit idle first.

```toml
[notify]
quiet_after = "30m"
```

| Key | Default | What it does |
| --- | --- | --- |
| `quiet_after` | `30m` | How long an agent may be idle on live work before its lead is told. `skein fleet check` refuses a value that is not a time. |

## `[report]`

The morning report (`skein fleet report`) has a section called the night in numbers.
For each agent and for the fleet, it counts what happened in the report's span:

- restarts;
- turns that failed at the usage limit;
- turns that failed for any other reason;
- the minutes its sessions ran.

The counts come from the events skein-engine keeps. A count it could not read
says unread, never 0. `[report]` says which counts are worth a flag under the
table, and how near a session's start a note's delivery is for the report to
count the note as the wake that started it.

```toml
[report]
wake_within = "1m"     # a note delivered this near a session's start woke it
restarts_flag = 3      # flag an agent restarted this often in the span
failed_turns_flag = 3  # flag an agent with this many failed turns
note_held_after = "15m" # a note or event held this long is overdue
night_min = "8h"        # a span shorter than this is not judged as a night
```

| Key | Default | What it does |
| --- | --- | --- |
| `wake_within` | `1m` | A note delivered to an agent within this time of a session's start counts as the wake that started the session. `skein fleet check` refuses a value that is not a time, `never`, or one past 10m: past it, a note to a session already at work would read as its wake. |
| `restarts_flag` | `3` | An agent with at least this many restarts in the span is flagged. A compact or a clear is not a restart. `0` flags nothing. `skein fleet check` refuses a value below 0. |
| `failed_turns_flag` | `3` | An agent with at least this many failed turns in the span is flagged. A turn that failed at the usage limit is counted under limits hit, not here. `0` flags nothing. `skein fleet check` refuses a value below 0. |
| `note_held_after` | `15m` | A note waiting in an agent's inbox, or an event not yet taken in, for longer than this is overdue, and the night is open. `skein fleet check` refuses a value that is not a time above 0. |
| `night_min` | `8h` | `skein fleet report --check` judges a span shorter than this as open, not as a night. `never` judges any span. `skein fleet check` refuses a value that is neither a time nor `never`. |

`skein fleet report --check` judges the night from these records alone and exits 0
when nothing stands open and nothing is unread, 1 when something stands open
(a dialog unanswered, a note or event held past `note_held_after`, a failed
notice, a stall, a start still queued) and 4 when something could not be read,
even beside an open item. An unread count is never 0. The report lists each
reason; `--json` prints the verdict.

## Probes

A check that needs no model turn is a `[[probe]]` in machine.toml: a command the Engine runs on a
timer, which tells its agent only when it fails. A probe that passes costs no token.

```toml
# machine.toml
[[probe]]
name    = "disk"                    # told apart by its name; each is used once
command = ["df", "-h", "/"]         # the program and its arguments, never a shell line
every   = "10m"                     # at least 1m
agent   = "hub"                     # the roster agent told when the command exits non-zero
timeout = "30s"                     # optional, 30s unset, never past every
```

The command runs with a bare environment, in a folder of skein's own and within its timeout; skein
does not sandbox what it does. `skein fleet check` refuses an empty command, an unnamed agent, an `every`
under a minute or not a time, a `timeout` past `every` and a name used twice, and warns of a probe
whose agent this roster does not name: machine.toml is the whole machine's, so another fleet's
roster may. Each fleet whose roster names the agent runs the probe.

The Engine runs a probe `every` after its last run, which the fleet's database keeps, so a restart
neither repeats a run nor skips one; `skein fleet start -n` names each one. While a fleet the Engine keeps has
a probe, the Engine does not stop by itself, whatever `rest_after` says, since nothing else would
run it. A command that exits 0 tells nobody. A non-zero exit sends its agent one note, with the exit code and the end of the output,
redacted, as much of it as fits the note's 1,000 bytes, and wakes the agent as `skein agent send --held`
does, inside the checks on a start; a stop still keeps it stopped. It sends no more while the failure
lasts, whatever the exit code becomes; the next pass re-arms it. A run that reads nothing (a
program not found, a timeout, output past 8 MiB) wakes
nobody: the first and the third in a row are a `probe.unread` line in the history.
