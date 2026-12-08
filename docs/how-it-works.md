# How skein works

## One file per concern

`skein.toml` holds the roster and the project's `[defaults]`. What a kind of agent runs with
(its model, effort, MCP servers, permission mode and allow rules) goes in
`kinds/<kind>.toml`, and one agent's exceptions in `agents/<name>.toml`. The machine's own
limits are in `~/.config/skein/machine.toml`: how many agents may run, the memory and disk
floors, and the heavy-job slots. Instructions are Markdown beside each file: `skein.md`,
`kinds/<kind>.md`, `agents/<name>.md`. Every file is optional; skein ships starter kinds
`builder`, `e2e`, `lead` and `reviewer`. `skein config show NAME` prints what an agent gets
and where each value came from. [Configuration](configuration.md) says what each key does.

## Guardrails on every start

A start is checked against the cap, its team's share, its kind's maximum, the project's
phase, the machine cap, free memory, free disk and the Claude account's usage, in that order.
A start that doesn't fit is queued, never forced, and the plan says why. An agent idle at its
prompt can be parked to make room: closed with its worktree and conversation kept, and resumed
by its next start.

## Status is the runtime's own

Whether an agent is working, idle or waiting on you comes from Claude Code itself: its hook
events, then `claude agents --json`, then its session records. `skein status` reads the hook
events from skein-engine, so with none running it goes by the list and the records, and it and
`skein plan` say so. What skein can't read is shown as unread, never guessed.

## Stopping is a stand-down

`skein stop` asks the agent to finish, commit and push, and closes the session only when the
tree is clean and pushed. A refused stop says what is unsaved. skein never kills a session.
With the Engine down, `skein stop` asks for the stand-down itself, ends the session once the
tree is clean and pushed, and says its lines are not recorded.

## The Engine

`skein-engine` is one program per user, run by the login service: launchd on macOS
(`dev.skein.engine`), a systemd user unit on Linux (`skein-engine.service`). `skein up --apply
--watch` writes its unit, loads it and puts the fleet on its list. The Engine runs each listed
fleet's rounds in a worker process of its own, with the PATH, HOME and config home of the
shell that ran `up`, so a fault in one fleet's worker ends no other's. A worker that ends runs
again while its fleet is listed. `skein down --apply` takes the fleet off the list.

The unit runs the `skein-engine` in the folder `skein` is in, and never looks for it on
`PATH`; where it is not there, `skein setup` and `skein up --apply --watch` say so by name.
Each fleet's record is a DuckDB database in skein's state folder, written through one writer,
and the machine has one of its own.

**An Engine no unit keeps.** A person's `up`, `start`, `run`, `park` or `send` hands its round
to the Engine, and starts the Engine where it does not answer: through its unit where one is
installed, else the `skein-engine` beside `skein`, which then runs on its own and is not kept
up at login. That command says so in one line, and `skein doctor` says it while it runs that
way; `skein up --apply --watch` installs the unit, stopping that Engine first so the unit's is
the one Engine. One that can't be brought up within 30s is refused, not ready, saying what
failed and `skein engine start`. An agent's command never starts the Engine, and nor does
`skein stop`.

**Coming back.** The service manager starts the Engine again when it dies, and leaves it
stopped after a clean exit. `[engine]` in machine.toml changes that: `restart_pause` is the
one pause before each start again (`"60s"` unless set, at least `"5s"`), and `restart =
"off"` leaves a dead Engine stopped until the next login. `skein setup --apply` writes both
into an installed unit. Starting the Engine at boot with nobody logged in is yours to set up:
a login item on macOS, `loginctl enable-linger` on Linux.

## Root and credentials

skein never runs as root, and holds no credentials. It uses the git, gh and Claude logins
already on the machine and never prompts for one.
