# Configuration

What goes in each file is in [how skein works](how-it-works.md). This page takes the
keys a project or a machine sets beyond the roster itself: the machine's limits, notices,
the record, permissions, a repo's hooks and the launcher.

## The machine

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

**Keeping a machine awake.** `hold_awake = "while-working"` in machine.toml keeps a Mac
(caffeinate) or a Linux machine (`systemd-inhibit`) from idle sleep while any session skein
started is running. Where logind or polkit refuses the hold, as on an ssh or headless
session, the session starts anyway and its start event says the machine may sleep.

**Several Claude accounts.** skein reads every Claude config home on the machine, and an
agent may pin one by label (`account = "work"`). The plan says where each start runs.

**The ssh launcher, opt-in.** machine.toml can name another machine of yours that skein
reaches over ssh: machine.toml's `[launcher]` with `kind = "ssh"` and the
`host`. It is never a roster's key and never a default. skein runs the system `ssh` by its
argv in batch mode, as you, with your own keys and `known_hosts`, and still listens on
nothing and holds no credential. The key is read and checked, and no start runs over
ssh. [SECURITY.md](SECURITY.md) says what you
trust with it.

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
manager's install. `up` plans the arm ahead of a repo's first start; `check` and `doctor` run
`hatch hook armed` and are red, naming the agents, for a clone whose pushes run none of its
hooks; `status` says the same from git's config alone. A machine without hatch is a warning
and a red line in `doctor`, never a refused start.

## Notices

An agent's notes to its lead, and to whoever pushed a CI run it waits on, go out as they come,
once per episode. A person is told only by a route: who is told what, through which channel and
when is the roster's to say, in `skein.toml`, and with no route nothing is sent to the address
in machine.toml's `[notify]`. `plan` and `doctor` say so. `check` reads the routes and refuses
a mistake at its line.

```
# skein.toml
[notify]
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

With no route for a kind, no one is told of it. An ask is told once on each channel at each
step, and an answered ask takes no later step. Each notice sent is a row in the fleet's
database. The two files an older skein kept them in, `notified.json` and `notify-retry.json` in
the project's state folder, are read no more, and `skein prune` removes them.

## What the record keeps

`skein.toml` says how much of each kind of content is kept, and for how long:

```
# skein.toml
[record]
classes   = { prompts = "hash", tool_inputs = "redacted", transcripts = "full" }
retention = { full = { for = "400d", then = "redacted" }, hash = { for = "7y", then = "nothing" } }
```

The classes are `full`, `redacted`, `hash` and `pointer`, most kept first. `for` is a number and
`d` or `y`; `then` is a class that keeps less than the one it follows, or `nothing`; both are
required. Unset, nothing is ever deleted. `check` refuses a `[record]` it cannot apply as
written, and both keys are part of each agent's configuration version. Nothing deletes or
rewrites content by them.

`anchor` sends the head of this machine's [ledger chain](ledger-chain.md#anchors) somewhere
skein cannot rewrite it:

```
# skein.toml
[record]
anchor = { to = "https://tsa.example.com/stamp", every = "1h" }
```

`to` is a time stamp service (RFC 3161) at an http or https address with no user, password or
query, or the full path of a folder each receipt is written to once. `every` is an hour when
unset. Unset, nothing is sent. The chain skein-engine keeps gets a line when the machine that
orchestrates the fleet is first recorded or changes, and a restore's `gap` line, not for the
actions in the local ledger file.

## Permissions

Seven keys are Claude's own and are written in its block, `[runtime.claude]`, at the top of
`skein.toml`, `kinds/<kind>.toml` or `agents/<name>.toml`: `permission_mode`,
`cross_session_inbound`, `remote_control`, `chrome`, `plugins`, `plugins_enabled` and
`claude_ai_skills`. Set anywhere else, they are refused at their line. A table runs to the next one, so the block goes after a file's other keys:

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

`skein doctor` also prints the roster's policy floor: Claude's managed settings file
(`allowManagedHooksOnly`, telemetry locked off, and `bypassPermissions` disabled unless an
agent of the roster runs in it) and the admin location it goes to. That file sets policy for
every Claude session on the machine, so skein writes it only on a machine whose
`machine.toml` says so:

```
# ~/.config/skein/machine.toml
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

