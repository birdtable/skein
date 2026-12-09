<p align="center">
    <img width="72" alt="" src="docs/skein.svg" />
</p>

<h1 align="center">skein</h1>

<p align="center"><strong>Your AI coding agents, written down once and kept to it.</strong></p>

<p align="center">
    <a href="https://github.com/birdtable/skein/releases"><img src="https://img.shields.io/github/release/birdtable/skein.svg" alt="Latest release"></a>
    <a href="https://pkg.go.dev/github.com/birdtable/skein"><img src="https://pkg.go.dev/badge/github.com/birdtable/skein.svg" alt="Go reference"></a>
    <img src="https://img.shields.io/badge/licence-Apache--2.0-blue" alt="Apache-2.0 licence">
    <img src="https://img.shields.io/badge/go-1.27%2B-00ADD8" alt="Go 1.27+">
    <img src="https://img.shields.io/badge/runs%20on-macOS%20%C2%B7%20Linux-4c1" alt="macOS, Linux">
</p>

skein is for anyone who runs more than a couple of Claude Code agents on one project. You
write the agents down in one file, `skein.toml`: each one's name, kind, repo and who it
reports to. skein starts what is missing, starts again what crashed, briefs each session on
who it is, and stands an agent down only once its work is pushed.

<p align="center"><img width="760" alt="skein status --tree: the reporting tree from the person at the top, the hub working, the shop's lead idle, a builder not started, and a session skein did not start" src="docs/images/status.svg" /></p>

## Installation

Download an archive for macOS or Linux (amd64 and arm64) from the
[releases page](https://github.com/birdtable/skein/releases), check it against
`checksums.txt`, and put `skein` and `skein-engine` on your `PATH`, side by side:

```bash
VERSION=v0.2.2                                       # the release you picked
ARCH=darwin_arm64                                    # or darwin_amd64, linux_amd64, linux_arm64
gh release download "$VERSION" -R birdtable/skein \
  --pattern "skein_${VERSION#v}_${ARCH}.tar.gz" --pattern checksums.txt
shasum -a 256 -c --ignore-missing checksums.txt      # sha256sum on Linux; must say OK
tar -xzf "skein_${VERSION#v}_${ARCH}.tar.gz" skein-engine skein
mv ./skein ./skein-engine ~/.local/bin/
skein version
```

Each archive also carries `skein-engine`, built with cgo for DuckDB's library. On macOS it needs
macOS 15.0 or later; on Linux it is statically linked. The Engine's login unit runs the
`skein-engine` in the folder `skein` is in, and never looks for it on `PATH`; where it is not
there, `skein setup` and `skein up --apply --watch` say so by name. The binaries are not signed or notarised;
[docs/releasing.md](docs/releasing.md) says what a release holds and how it is made.

Or build it from source with Go 1.27 or later:

```bash
git clone https://github.com/birdtable/skein
cd skein
go tool -modfile=tools/task.mod task build     # ./skein, with the view's page built in (needs Node)
go tool -modfile=tools/task.mod task install   # into $GOBIN, or ~/go/bin
```

`go install github.com/birdtable/skein/cmd/skein@latest` works too, but that build carries
no page for `skein view`, and says so when you open it. Neither gives `skein-engine`, which
`up`, `start`, `run`, `park` and `send` need beside `skein`, and refuse without, saying where
they looked: build it there with cgo, `go build -o "$(dirname "$(command -v skein)")/skein-engine" ./cmd/skein-engine`
from the clone.

On Windows, install in a WSL distro: [docs/wsl.md](docs/wsl.md) says where the files go and how
to reach the page.

skein drives these, which you install yourself:

- **[Claude Code](https://claude.ai/code)**, the one runtime today.
- **tmux** or **[Superset](https://superset.sh)** to host the sessions.
- **git**, and **gh** for the repos skein clones.

## Quick start

From nothing to one agent running in tmux. Every command that changes something prints its
plan first and does nothing until you add `--apply`.

**1. Write a roster.** In an empty git repository beside your code:

```bash
skein init --project tidy --repo you/tidy           # what it would write
skein init --project tidy --repo you/tidy --apply   # skein.toml, and the first run log
skein check                                         # ok  1 agent, 0 teams, 1 kind, depth 1
```

That writes a roster like this one, which you grow one line at a time:

```toml
project  = "acme"
skein    = "0.1"
launcher = "tmux"
cap      = 3

[agents]
hub       = { kind = "orchestrator", repo = "acme/hq" }
builder-2 = { kind = "builder", reports_to = "hub", repo = "acme/shop", summary = "The shop's tickets, one at a time, each gated before review." }
```

**2. Ready the machine.** `skein setup` installs skein's Claude Code plugin, which briefs and
guards the sessions skein starts, and registers the project. It prints any step that is
yours. A start marks the folders it hands Claude trusted in the config home it starts in, so no
trust dialog waits for you: one key a folder in that home's `.claude.json`, named in the plan
first. `trust_folders = false` in skein.toml leaves the dialog to you.

```bash
skein setup
skein setup --apply
```

**3. Start it.**

```bash
skein doctor           # the claude found, its version, every config home
skein plan             # what up would do; exits 1 while something is to start
skein up --apply       # start it, inside the cap, memory, the disk and the account
skein status --tree    # every agent and its state
skein open builder     # the line that attaches you to its session
```

**4. Day to day.**

```bash
skein add e2e --kind e2e --apply    # one more agent
skein config show builder           # every setting, and the file and line it came from
skein send builder "ticket 41 is yours" --apply
skein report --since 18:00          # the morning report: what needs you
skein view                          # where the same answers as a page, which the Engine serves
skein stop builder --apply          # stand it down once its work is pushed
```

<p align="center"><img width="760" alt="skein init without --apply: the skein.toml and run log it would write, and the line that writes them" src="docs/images/init.svg" /></p>

## How it works

**One file per concern.** `skein.toml` holds the roster and the project's `[defaults]`.
What a kind of agent runs with (its model, effort, MCP servers, permission mode and allow
rules) goes in `kinds/<kind>.toml`, and one agent's exceptions in `agents/<name>.toml`. The
machine's own limits are in `~/.config/skein/machine.toml`: how many agents may run, the
memory and disk floors, and the heavy-job slots. Instructions are Markdown beside each file:
`skein.md`, `kinds/<kind>.md`, `agents/<name>.md`. Every file is optional; skein ships
starter kinds `builder`, `e2e`, `lead` and `reviewer`. `skein config show NAME` prints what
an agent gets and where each value came from.

**Guardrails on every start.** A start is checked against the cap, its team's share, its
kind's maximum, the project's phase, the machine cap, free memory, free disk and the Claude
account's usage, in that order. A start that doesn't fit is queued, never forced, and the
plan says why; `status` names the limit that holds it, `skein.toml`'s cap or the machine's.
Each team's share is of `skein.toml`'s cap, so where that cap is below `machine.toml`'s,
`plan` and `doctor` say so, with the seats each team gets under both. An agent idle at its
prompt can be parked to make room: closed with its worktree and conversation kept, and
resumed by its next start.

**A floor per fleet.** The cap's places are shared by every project on the machine.
`machine.toml` can give a project's fleet a floor, a count of those places it keeps:

```
# ~/.config/skein/machine.toml
cap = 12
[fleets.acme]   # the project's name, as its skein.toml gives it
floor = 3
```

The sharing rule is first come, first served: a fleet below its floor takes any free place,
and a fleet at or above it takes one only while more places are free than the other fleets'
floors still hold. A start the rule turns away is held as one at the machine cap is, and
nothing running is stopped to give a place back. `skein check` refuses a floor under 0, and
floors that add up to more than the cap. With floors and no `cap`, the cap is derived from
the machine's cores and memory, by `[memory]`'s numbers: starts are held to it, and `check`
holds the floors to it. In a Linux container the memory that is derived from,
`/proc/meminfo`, is the host's, not the container's cgroup limit.

**A screen is driven only while nobody is at it.** On a machine whose `machine.toml` has
`[guards.gui]`, a call that drives the screen (a computer-use or browser tool, or a shell line
that sends keystrokes or clicks) is held while the screen is locked or a person used the
keyboard or pointer within `idle`. A line that tells an app to type waits until that app is in
front. A reading the system doesn't give lets the call through, and the event record says what
was unread. Set `mode = "measure"` first: every call goes through, and each one that would have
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

**Status is the runtime's own.** Whether an agent is working, idle or waiting on you comes
from Claude Code itself: its hook events, then `claude agents --json`, then its session
records. `skein status` reads the hook events from skein-engine, so with none running it goes
by the list and the records, and it and `skein plan` say so.
What skein can't read is shown as unread, never guessed.

**Stopping is a stand-down.** `skein stop` asks the agent to finish, commit and push, and
closes the session only when the tree is clean and pushed. A refused stop says what is
unsaved. skein never kills a session.

**It never runs as root, and holds no credentials.** skein uses the git, gh and Claude logins
already on the machine and never prompts for one.

## The commands

`skein <command> --help` says what each one does, with examples. Run `skein` alone at a
terminal and it offers them.

| Command | What it does |
|---|---|
| `skein init` | a starter `skein.toml` and run log; `--team 3` for a lead, a builder and an e2e agent |
| `skein add NAME --kind KIND` | add an agent to the roster |
| `skein team TEAM` | the agents on no team become a team under a new lead, each keeping its name, worktree, session and config |
| `skein adopt SESSION --as NAME` | bring a Claude session skein did not start into the roster |
| `skein rename OLD NEW` | call an agent something else once it stands down: its roster lines, files, state, session and worktree move; its branch stays |
| `skein remove NAME` | take an agent out of the roster once it stands down, refusing unsaved work, and archive what its launcher made for it |
| `skein check` | check `skein.toml` and every file beside it, naming each key it sets that this version does not act on |
| `skein config show NAME` | an agent's effective config, each value with its file and line |
| `skein config diff NAME` | that config against the one the agent last started with: exit 1 when it changed |
| `skein status`, `skein ps` | every agent and its state; `--tree` for the reporting tree |
| `skein plan` | the roster against what runs, and each guard's verdict |
| `skein up` | start what the roster names and isn't running; `--watch` keeps doing it |
| `skein down` | take the project's watch off skein's Engine, the one login unit per user (launchd on macOS, a systemd user unit on Linux), so it does not come back at login; the Engine runs on; stops no agent |
| `skein engine start` | start a stopped Engine through the service manager, or, with no unit installed, `skein-engine` beside `skein`; wait up to 30s for its socket to answer, and list each fleet it resumes with its roster's agents; a dry run without `--apply`; an agent is refused |
| `skein engine stop` | stop the Engine, after a plan of each fleet it runs and its agents; it exits cleanly, so the service manager leaves it stopped until `skein engine start` or your next login; running agents are not stopped, but until the Engine is up again every tool call of theirs is refused; with `--park-first` each agent idle at its prompt is parked first, and one that can't be parked stops nothing; a dry run without `--apply`; an agent is refused |
| `skein engine restart` | the same plan, then stop the Engine and start it again, through the service manager or, with no unit installed, as `skein engine start` does; agents are not stopped, and their tool calls are refused until it answers |
| `skein engine log` | the last 50 lines of the Engine's log: asked of the Engine while it is up, read from its day files while it is down, and the panic file named when it holds anything; it starts nothing, and an agent is refused |
| `skein start NAME` | start one agent, or say why it is queued |
| `skein run KIND [TASK]` | a throwaway agent of a kind, counted against the cap |
| `skein stop NAME` | stand an agent down once its work is pushed |
| `skein park NAME` | close an idle agent now, keeping its worktree and conversation |
| who may | inside an agent's session, `start`, `stop` and `park` act only on that agent and the agents under it; a top agent and a person act on anyone |
| `skein send NAME TEXT` | a note to an agent, waking it if it sleeps |
| `skein release NAME` | deliver the notes held for an agent, waking it if it sleeps |
| `skein wait OWNER/REPO RUN\|TAG\|BRANCH` | be told once in the inbox when a CI run ends, even one that ended before the ask; needs the project on the Engine (`skein up --apply --watch`), whose rounds read it |
| `skein stop A B C` | stand several agents down, each checked on its own |
| `skein stop --all` | stand every running agent down, leads last; `--team T` for one team; each refusal says what is unsaved |
| `skein setup` | install skein's plugin and register the project |
| `skein job [NAME -- CMD]` | run a heavy command in one of the machine's job slots; bare, who holds and waits, each with its lead and roster, and a holder whose run has used no CPU time for its job's `stall_after` (30m) as stalled, which its lead is told |
| `skein job history` | each job run on this machine: queued, started, ended, exit, and the load and memory pressure at each end; `--since 24h`, `--agent A`, `--json` |
| `skein prune` | the agents' folders in skein's state that may go |
| `skein report` | the morning report: what needs you, failures, stalls, the night in numbers, tokens and wakes over every session of the window, from skein-engine's records |
| `skein hook claude EVENT` | what Claude Code runs for each event of a session skein started. Never typed |
| `skein view` | the read-only live view of every project on the machine |
| `skein open NAME` | print the line that attaches you to an agent's session |
| `skein projects` | the projects skein knows and the roster each names; `add` and `forget` change the list with `--apply` |
| `skein doctor` | what this machine gives skein, read-only |
| `skein version` | this build |
| `skein proven TREE` | whether the run logs hold a passing verdict for that git tree; the pre-push hook asks it. It only reads |
| `skein verify` | check the fleet's ledger as skein-engine keeps it, each machine's chain on its own; exit 1 where one breaks. It only reads ([the ledger's chain](docs/ledger-chain.md)) |

**Exit codes** follow `sysexits`, so a script can tell a refusal from a blind spot:

| Code | Meaning |
|---|---|
| 0 | done, or nothing to do |
| 1 | any other failure |
| 2 | `plan` found what runs differs from the roster, or `config diff` found a change |
| 64 | the command line is wrong |
| 69 | a reading could not be taken, so nothing starts |
| 75 | a guardrail refused: a start queued, unsaved work, or skein run as root |
| 78 | `skein.toml` does not pass `skein check` |

A command finds its roster from `--file`, `--project`, `SKEIN_FILE`, `SKEIN_PROJECT`, the
`skein.toml` in the current folder, or the one project skein knows, in that order:

```bash
skein status --project acme
SKEIN_PROJECT=acme skein park builder-2 --apply
```

## The view

The Engine serves Skein Web, a read-only page of every project on the machine, on
`127.0.0.1:7420` (machine.toml's `view_addr`) and nowhere else, for as long as it runs: what
each agent is doing, its conversations with the others, and the project as it was earlier. It
writes nothing, loads nothing from elsewhere, and answers only to loopback's names. `skein view`
says where it answers, opened on the project you are in, and serves nothing itself; where
nothing answers, it says so and names `skein engine start --apply`. To read it from a phone, put
Tailscale in front of it:

```bash
skein view
tailscale serve --bg http://127.0.0.1:7420
```

On macOS, `skein setup --apply` takes away the launchd agent that served the page before the
Engine did, so the Engine can take its address. `?demo=1` shows the page on made-up data.

<!-- view-screens -->
<p align="center"><picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/view-home-dark.png">
  <source media="(prefers-color-scheme: light)" srcset="docs/images/view-home-light.png">
  <img src="docs/images/view-home-light.png" width="760" alt="The projects home: the machine, what needs you across every project, each project, and the capacity planner">
</picture></p>

<p align="center"><picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/view-graph-dark.png">
  <source media="(prefers-color-scheme: light)" srcset="docs/images/view-graph-light.png">
  <img src="docs/images/view-graph-light.png" width="760" alt="skein view: the fleet as a graph, you at the top, the hub, each team in its box, and the overview in the panel">
</picture></p>

<p align="center"><picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/view-agent-dark.png">
  <source media="(prefers-color-scheme: light)" srcset="docs/images/view-agent-light.png">
  <img src="docs/images/view-agent-light.png" width="760" alt="An agent selected: its chain, reports and partners stay strong and the rest is muted, and the panel shows what it is doing">
</picture></p>

<p align="center"><picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/view-chat-dark.png">
  <source media="(prefers-color-scheme: light)" srcset="docs/images/view-chat-light.png">
  <img src="docs/images/view-chat-light.png" width="760" alt="Chat: a conversation between two agents, rebuilt from both transcripts, with its provenance">
</picture></p>

<p align="center"><picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/view-replay-dark.png">
  <source media="(prefers-color-scheme: light)" srcset="docs/images/view-replay-light.png">
  <img src="docs/images/view-replay-light.png" width="760" alt="Replay: the fleet as it was two hours ago, the scrubber amber, every number as of then">
</picture></p>

<p align="center"><picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/view-list-dark.png">
  <source media="(prefers-color-scheme: light)" srcset="docs/images/view-list-light.png">
  <img src="docs/images/view-list-light.png" width="760" alt="The list: every agent by team, what it is doing, for how long, its context and messages">
</picture></p>

<p align="center"><picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/view-phone-graph-dark.png">
  <source media="(prefers-color-scheme: light)" srcset="docs/images/view-phone-graph-light.png">
  <img src="docs/images/view-phone-graph-light.png" width="390" alt="On a phone: skein view: the fleet as a graph, you at the top, the hub, each team in its box, and the overview in the panel">
</picture></p>

<p align="center"><picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/view-phone-list-dark.png">
  <source media="(prefers-color-scheme: light)" srcset="docs/images/view-phone-list-light.png">
  <img src="docs/images/view-phone-list-light.png" width="390" alt="On a phone: the list: every agent by team, what it is doing, for how long, its context and messages">
</picture></p>
<!-- /view-screens -->

## A repo's git hooks

A push from an agent's worktree runs the hooks its repo holds on origin's default branch,
armed once in the repo's main clone by hatch (`hatch
hook arm`), so no branch checked out changes them. Without a setting, skein arms `hooks/` or
`.githooks/`, the first the default branch holds. A repo says otherwise in `skein.toml`:

```
# skein.toml
[repos."acme/shop"]
hooks = "ci/git-hooks"   # a folder of the repo; or lefthook, husky, pre-commit, overcommit; or "none"
```

A hook manager's name is read and reported, never run: skein runs no `npm install` and no
manager's install. `up` plans the arm ahead of a repo's first start; `check` and `doctor` run
`hatch hook armed` and are red, naming the agents, for a clone whose pushes run none of its
hooks; `status` says the same from git's config alone. A machine without hatch is a warning
and a red line in `doctor`, never a refused start (R9).

## Notices

An agent's notes to its lead, and to whoever pushed a CI run it waits on, go out as they come,
once per episode. A person is told only by a route: who is told what, through which channel and
when is the roster's to say, in `skein.toml`, and with no route nothing is sent to the address
in machine.toml's `[notify]`. `plan` and `doctor` say so. `check` reads the routes and refuses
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

A turn the account's usage limit ended reads `idle`, with the note `limit, until 14:40Z`: the latest
reset of the account's full windows, as the switcher read it, or `limit, reset unread` where it read
no full window. Until then skein tells no one of it as stalled and the idle stand-down leaves it be.
Once `limit_resume_after` has passed the reset, skein posts the agent one note telling it to carry on,
never to a person; a reset never read gets none, and the agent stays limited. A turn that ended on any other
API error is continued: once `turn_retry_gap` has passed, skein posts the agent a note telling it to
continue, one for each failed turn and never to a person. After `turn_retries` failed turns in a row,
skein stops continuing it and tells its lead once:

```
# machine.toml
[notify]
turn_retry_gap = "2m"   # the default
turn_retries   = 3      # the default; 0 continues none
limit_resume_after = "5m"  # the default: the wait past a limit's reset
```

`operator = "none"` is a project that tells no person: `plan` and `doctor` say nothing of a
missing channel or route to a person, `check` refuses a route with `to = "operator"`, and `config
show` and each agent's brief say `notices to a person: none, by skein.toml`.

A notice to you that can't be sent is said by `skein status`, `skein doctor` and the view, from
the first failure until one is delivered again: how many, since when, the last try and what it
said, and when skein tries again. A notice whose ask has closed is not tried again, but it still
counts until one is delivered. The view shows it in Needs you as `Notices to you are not getting
through`. Where the Engine does not answer, they say whether notices reach you is unread.

With no route for a kind, no one is told of it. An ask is told once on each channel at each
step, and an answered ask takes no later step. Each notice sent is a row in the fleet's
database.

In a state nobody watches (`unattended = true` in its `[states.<name>]`), a notice goes to its
lead as ever, and a step to a person is cut instead of sent: its row stays, in the state
`cut`, counted as its step, and goes if its ask is still open once the state is attended again.
`tell` names the kinds a person is still sent then; it is empty by default, and `check` refuses a
kind that is not info, ask or approval and a `tell` on a state that is not unattended.

A question that reaches the lead then says how to decide it: `skein send <asker> "<answer>"
--decides <ask> --apply`, with `--opinion <agent>` when another agent's view decided it. The
answer goes to the asker as any note does, and the fleet's database keeps it as the question's
decision, with who answered, when it was asked and decided, the answer's digest and whose opinion
it took, and a line in the ledger. `skein report` puts what was decided first, then the questions
still cut or recorded with no answer, each with the `--decides` key that answers it.

A question an agent asks a person with AskUserQuestion is not left waiting at the dialog. In an
unattended state, a question from an agent `ask` names, or from one that reports to no one, is
recorded instead: the agent is told to carry on with its own default, its lead gets the
question with the line that decides it, the record keeps it, and a person gets it only where
`tell` lists asks. An agent `ask` leaves out that has a lead is told to send its question up the
ladder. `ask_mode = "block"` on the state, or in an agent's or a kind's file, lets a question
from an agent `ask` names wait for a person instead; an agent's or kind's `ask_mode` wins over
the state's, and `record` is the default. Where the question can't be recorded, it waits, so it
is never lost. `skein report` adds the minutes sessions sat blocked on a person, per phase and
config version, and a question still waiting is unread there, never 0 minutes.

```
# skein.toml
[states.night]
unattended = true
ask        = ["hub"]
tell       = ["approval"]   # an approval still reaches a person at night
ask_mode   = "record"       # the default: the hub's question is recorded and it goes on
```

## What the record keeps

The detail of what a session did, its events, tool calls, API calls, steps and cost lines, is
kept `keep_days` days, 400 when unset; the facts of a run (sessions, starts, totals,
decisions, messages, outcomes and the rest) and the ledger are never aged out. A fleet's
database takes `keep_days` under `[record]` in its `skein.toml`, and otherwise `keep_days`
under `[store]` in machine.toml:

```
# skein.toml
[record]
keep_days = 400

# machine.toml
[store]
keep_days   = 400    # each fleet whose skein.toml sets none
sweep_every = "24h"  # a duration of 1h or more

[inbox]
note_keep_days = 7   # a long note's file, after its delivery
```

`skein-engine` sweeps each owned fleet's database at its start and once every `sweep_every`:
it deletes the detail older than `keep_days` of each session whose total Claude has written,
and of none, keeps a row a kept decision or message points at, and writes one ledger line,
`swept`, per table, with the cut-off, the count, the rows kept for a session with no total yet,
and the setting and its file's version that set the rule. Then it checkpoints, so the file gives
the space back. A long note's file goes `note_keep_days` after the last note naming it was
taken. `check` refuses a `keep_days` or `note_keep_days` under 1 and a `sweep_every` under an
hour, naming the key.

`anchor` sends the head of this machine's [ledger chain](docs/ledger-chain.md#anchors)
somewhere skein cannot rewrite it:

```
# skein.toml
[record]
anchor = { to = "https://tsa.example.com/stamp", every = "1h" }
```

`to` is a time stamp service (RFC 3161) at an http or https address with no user, password or
query, or the full path of a folder each receipt is written to once. `every` is an hour when
unset. Unset, nothing is sent. Today the chain skein-engine keeps gets a line when the machine
that orchestrates the fleet is first recorded or changes, and a restore's `gap` line, not for
the actions in the local ledger file.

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
lists, an allow-list as `plugins_enabled` is: skein writes each named skill `"on"` and every
other one the folder holds `"off"` in Claude's `skillOverrides`, in the session's settings, which
takes a skill out of what the session is told. A plugin's own skills are its plugin's, cut by
`plugins_enabled`. `[]` turns every one off, and unset leaves the home's own. Where the folder
can't be read, the start writes no skill list and says so.

`skein hook floor <agent>` shows what a start puts in the agent's context before any work, part
by part: skein's brief and skills, the plugins and the config home's skills, and Claude's own
tool definitions and system prompt. Each is in tokens, estimated as its bytes over
`[brief] chars_per_token` in `skein.toml` (4 unset), and each is read twice: before the roster's
cuts and after them, as the agent starts. A part skein can't read, Claude's own two always among
them, says unread, never 0, and the total says the start context is more than it counts. It
names the keys that would cut what is on, and it only reads.

`[brief] max_chars` in `skein.toml` caps skein's own brief: 9500 unset, today's cap, and from
2000 to 9500 when set. Past the cap the instructions are cut, and each cut names the file a
session reads for the rest. `skein hook floor` lists what the cap cut.

`claude_ai_skills = false` keeps the skills the account syncs from claude.ai out of a session:
skein writes Claude's own `syncClaudeAiSkills = false` in the session's settings, which blocks
and hides them for that session alone and moves nothing. The narrowest level that sets it wins.
Unset leaves Claude's own, and so does `true`, since Claude honours only false. A misspelling of
the key is refused.

An agent runs in the permission mode its files set (`permission_mode`), and the allow rules
they set (`allow = [...]`) are what runs without asking. A command no rule allows is a
permission prompt, and an unattended agent has nobody to answer it. `skein config show
<agent>` prints the rules an agent gets, and the file and line each came from.

In `bypassPermissions` nothing prompts and the allow rules have no effect. Deny rules and
skein's own `PreToolUse` guards still hold, and `skein plan` and `skein doctor` name each
agent that runs in the mode. Claude's
[permission modes](https://code.claude.com/docs/en/permission-modes) page says to use it only
in isolated environments.

A plain deny is Claude's own glob, read over the whole command line from its start. A deny
with a flag between wildcards, such as `Bash(git push * --no-verify*)`, also refuses a
command that only quotes the flag, or that has the same flag in a command chained after it.
`skein check` warns on each one and prints the `[rules]` table to put in its place: skein's
gate matches a `[rules]` deny against each command's own words, so it catches the flag
however it is spelled and nothing else.

`skein doctor` also prints the roster's policy floor: Claude's managed settings file
(`allowManagedHooksOnly`, telemetry locked off, and `bypassPermissions` disabled unless an
agent of the roster runs in it) and the admin location it goes to. That file sets policy for
every Claude session on the machine, so skein writes it only on a machine whose
`machine.toml` says so:

```
# machine.toml
[floor]
write = true    # skein setup --apply writes the managed file; missing or false writes nothing
```

Without the key `skein setup` says what it would write and where, and a person installs the
file as admin. With it, `skein setup --apply` writes the file where you can already write its
folder. Where you can't, setup writes nothing, names the path and leaves it to a person with
admin rights. skein never asks for sudo and never changes a folder's rights.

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
agent's settings; `skein plan` and `skein doctor` warn while it is missing. See Claude's
[cross-session messaging](https://code.claude.com/docs/en/cross-session-messaging#control-inbound-messages).

## More

- **Several Claude accounts.** skein reads every Claude config home on the machine, and an
  agent may pin one by label (`account = "work"`). The plan says where each start runs.
- **Plans differ in their limits.** A plan has a five-hour window where it has one, a weekly
  window across every model always, and, on some plans, a weekly window of its own for one
  model. The account guard holds a start at `[guards] account_reserve` (95%) in each window
  it weighs: the five-hour and the weekly one for every agent, and a model's own week only
  for an agent on that model, which machine.toml maps to the window's name as cswap reads it:

  ```
  # ~/.config/skein/machine.toml
  [accounts.scoped]
  "<model, as the config writes it>" = "<the window's name, as cswap shows it>"
  ```

  A start held there is queued to that week's reset, and the plan names the window
  (`one-a is at 97% of its <window> 7-day limit`). A window that was not read refuses the
  start; `--past-limit` lifts a full window, scoped or not, never an unread one. `skein
  doctor` lists every window each account's reading holds, named the same way.
- **The ssh launcher, opt-in.** A machine's owner may let skein start agents on another
  machine of theirs over ssh: machine.toml's `[launcher]` with `kind = "ssh"` and the
  `host`. It is never a roster's key and never a default. skein runs the system `ssh` by its
  argv in batch mode, as you, with your own keys and `known_hosts`, and still listens on
  nothing and holds no credential. Today the key is read and checked, and no start runs
  over ssh. [SECURITY.md](SECURITY.md) says what you
  trust with it.
- **Budgets.** `[budgets]` in skein.toml sets a run's tokens (`per_run = { tokens = 2_000_000 }`)
  and a work item's (`per_item`), and `warn_at`, the percent of a budget at which skein warns
  (80 when unset). A kind's file may set its own: `budget = { per_run = { tokens = 300_000 } }`.
  A budget warns and never stops an agent: stopping is yours, so `check` refuses a `mode`. A
  budget nothing sets is none; one that can't be read is unread, never 0. A budget's tokens
  are input, output and cache writes; cache reads are left out. `skein usage` shows each
  agent's tokens over `day_window` and `week_window` (the last `"24h"` and `"7d"` when unset,
  a length above 0 that `check` holds), its account, its ceiling (`per_run`, or none), and
  whether its tokens over `day_window` are past `warn_at` of it. An instance takes its kind's
  budget; a session skein did not start shows its tokens with the verdict `none`; then the week's tokens by the kind of action and
  the share of input the cache served, by model. `--json` prints the same. Without
  skein-engine, the tokens are unread. `status` and the morning report name each agent whose
  day is at `warn_at` of its ceiling or past it, and each open work item at `warn_at` of its
  `per_item` or past it. Each round of `skein up --watch` tells the agent's lead once per item and budget, through
  its inbox and never a person's channel, and the ledger keeps a `budget.warned` line.
  None of this stops an agent.
- **A repo's git hooks.** A push from an agent's worktree runs the hooks its repo holds on
  origin's default branch, armed once in the repo's main clone by hatch (`hatch hook arm`).
  skein arms `hooks/` or `.githooks/`, or what `[repos."acme/shop"] hooks` in skein.toml
  names: a folder of the repo, a hook manager (read, never installed), or `"none"`. Each
  round, with a start or without, reads whether the clone is still armed and arms it again
  where hatch says it is not, as after a bump of the pinned hatch on that branch: one `hatch
  hook armed` a repo a round, run as the clone's `tools/hatch.mod` pins it (`go tool`), or
  hatch on PATH where the repo pins none. `rearm = false` in the repo's table arms it only ahead of a
  start. `check` and `doctor` are red, naming the agents, for a clone whose pushes run none
  of its hooks.
- **An Engine no unit keeps.** A person's `up`, `start`, `run`, `park` or `send` hands its round
  to the Engine, and starts the Engine where it does not answer: through its unit where one is
  installed, else `skein-engine` beside `skein`, which then runs on its own and is not kept up
  at login. That command says so in one line, and `skein doctor` says it while it runs that
  way; `skein up --apply --watch` installs the unit, stopping that Engine first so the unit's
  is the one Engine. One that can't be brought up within 30s is refused, not ready, saying what
  failed and `skein engine start --apply`. An agent's command never starts the Engine, and nor does
  `skein stop`: with the Engine down, it asks for the stand-down itself and ends the session
  once the tree is clean and pushed (R3), and says its lines are not recorded.
- **The Engine coming back.** The service manager starts the Engine again when it dies, and
  leaves it stopped after a clean exit. `[engine]` in machine.toml changes that: `restart_pause`
  is the one pause before each start again (`"60s"` unless set, at least `"5s"`), and
  `restart = "off"` leaves a dead Engine stopped until the next login. `skein setup --apply`
  writes both into an installed unit. A fleet's worker that ends is run again by the Engine
  after `worker_restart_gap` (`"10s"`), doubled for each other end in `worker_restart_window`
  (`"30m"`); one that ended `worker_restart_max` (5) times in it is held, said once in the
  Engine's log, until its fleet is handed over again or the Engine starts again.
  `job_history_days` is how long the Engine keeps
  `skein job`'s runs, which `skein job history` reads (90 unless set, at least 1).
- **A hung Engine or round.** A fleet's round that runs past `round_limit` (`"15m"` unless set,
  at least `"1m"`) writes every goroutine's stack to the worker's log and ends the worker,
  which the Engine runs again. The Engine asks its own door "are you up" every `door_every`
  (`"1m"`, at least `"10s"`), and one that does not answer within `door_limit` (`"30s"`, at
  least `"5s"`) ends the Engine the same way, stacks in its log, for its unit to start again.
  Each is an `[engine]` key in machine.toml, a time in whole seconds. `skein status` says
  when the fleet's worker last finished a round.
- **The Engine's log.** The Engine started by its unit or by skein writes its log to
  `engine/engine.log` in skein's state folder, a new file at local midnight, the old ones
  beside it named for their day. `log_keep` under `[engine]` in machine.toml is how many
  files it keeps, today's among them (7 unless set, at least 1, which `skein check` holds).
  What the process prints before its log takes over, or a crash's trace, goes to
  `engine/engine-panic.log`, which `skein engine log` names when it holds anything. A unit
  written before this logs to `engine.log` itself until `skein setup --apply` writes it again.
- **Keeping a machine awake.** `hold_awake = "while-working"` in machine.toml keeps a Mac
  (caffeinate) or a Linux machine (`systemd-inhibit`) from idle sleep while any session skein
  started is running. Where logind or polkit refuses the hold, as on an ssh or headless
  session, the session starts anyway and its start event says the machine may sleep. On
  Windows a hold ends with the hook that asks it, so none is kept, and the start event says so.
- **Exporting a fleet's database.** `skein export <fleet>` names the export, and with
  `--apply` has `skein-engine` write every table of the fleet's database to a Parquet file of
  its own, in a new folder under `exports` beside the database, with a manifest of the rows
  and a sum of the files. The Engine checks the folder against its sum before it answers.
  `--name` names the folder, the time in UTC when unset.
- **Restoring a fleet's database.** `skein restore` names the newest backup of the fleet's
  database, its age and how many ledger lines were written since, and with `--apply` the
  Engine puts it in the database's place, keeps the replaced one beside it, writes one
  `gap` line in the restored ledger naming the backup's time, and checks the ledger's
  chain. Only a person applies it.
- **Restoring the machine's database.** `skein restore --machine` does the same for the
  machine's own database, which holds no ledger, so there is no `gap` line and no chain to
  check.
- **Backing up the Engine's databases.** `skein backup` shows which databases `skein-engine`
  holds, the machine's and each owned fleet's, and with `--apply` has it copy each into one
  file while agents run. The folder is `--to`, or `to` under `[backup]` in machine.toml; the
  newest `keep` copies of each database stay (7 when unset). With `every = "24h"` there (a
  duration of 1m or more; `never` when unset) the Engine copies each database again once its
  newest copy is that old. `skein doctor` says how old each database's newest copy is and
  which file it is, or that no backup is set. Restoring from a copy is not built.
- **How fast the databases grow.** Every hour the Engine measures the machine's database and
  each owned fleet's, its file with its write-ahead log, into a row a day in the machine's
  database. `skein doctor` says each one's size and how much it grew a day over the last week,
  and warns of one growing faster than `store_growth` under `[disk]` in machine.toml (`"1G"`
  a day when unset, `"0"` turns the warning off; `skein check` refuses a value that is not a
  size). The morning report says them in one line: all of them together, their growth a day
  and the fastest. A size that could not be read is said unread, never 0, and so is the
  growth of a database measured on one day only.
- **Extending skein.** [docs/extending.md](docs/extending.md) says how to add a launcher, a
  status source, an account reader or a guard.
- **Exit codes.** [docs/exit-codes.md](docs/exit-codes.md).

## Systems

macOS and Linux. Windows is not supported. The launchd agents are macOS only; on Linux the Engine is a systemd user unit. A release's
`skein-engine` needs macOS 15.0 or later.

## Stability

v0: commands, flags and the files' keys may change between minor versions.
[CHANGELOG.md](CHANGELOG.md) says what each release changed.

## Contributing

Issues and pull requests are welcome. See [CONTRIBUTING.md](CONTRIBUTING.md).

A push to `main` is refused while a `docs/register` row still holds the `PR_LINK` placeholder (`hooks/pre-push`, the push tier's `task register-placeholder`); a branch may carry it until its pull request has a number.

A push runs the push tier through the pre-push hook (`task pre-push`, the full one on main), and `task verify` runs before a merge. The workflows in `.github/workflows` are `release.yml` (builds and publishes a release, started by a person naming its tag), `test.yml` (a pull request's tests and a drain's proof), `long-runs.yml` (the long checks, every night and by hand), `public-text.yml` (the text a pull request would publish), and `module.yml` and `go-live.yml` (a published version fetched through the Go proxy, and installed on a clean runner, each started by a person).

## Security

Please report a vulnerability privately, as [SECURITY.md](SECURITY.md) says, never in a
public issue.

## Licence

[Apache-2.0](LICENSE), with the [NOTICE](NOTICE) every archive carries.
