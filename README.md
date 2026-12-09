<p align="center">
    <img width="72" alt="" src="docs/skein.svg" />
</p>

<h1 align="center">skein</h1>

<p align="center">
    <a href="https://github.com/birdtable/skein/releases"><img src="https://img.shields.io/github/release/birdtable/skein.svg" alt="Latest release"></a>
    <a href="https://pkg.go.dev/github.com/birdtable/skein"><img src="https://pkg.go.dev/badge/github.com/birdtable/skein.svg" alt="Go reference"></a>
    <img src="https://img.shields.io/badge/licence-Apache--2.0-blue" alt="Apache-2.0 licence">
    <img src="https://img.shields.io/badge/runs%20on-macOS%20%C2%B7%20Linux-4c1" alt="macOS, Linux">
</p>

skein runs a project's Claude Code agents from one file. You list the agents in `skein.toml`;
skein starts the ones that are missing, tells each session who it is and who it reports to,
holds starts to what the machine can take, and stops an agent only once its work is pushed.

<p align="center"><img width="760" alt="skein status --tree: the reporting tree from the person at the top, the hub working, the shop's lead idle, a builder not started, and a session skein did not start" src="docs/images/status.svg" /></p>

## Installation

Download the archive for your system from the
[releases page](https://github.com/birdtable/skein/releases): `darwin_arm64`, `darwin_amd64`,
`linux_amd64` or `linux_arm64`. It holds three programs, `skein`, `skein-engine` and `skein-hook`, which must
sit in the same folder on your `PATH`.

```bash
curl -fLO https://github.com/birdtable/skein/releases/download/v0.4.0/skein_0.4.0_darwin_arm64.tar.gz
curl -fLO https://github.com/birdtable/skein/releases/download/v0.4.0/checksums.txt
shasum -a 256 -c --ignore-missing checksums.txt   # sha256sum on Linux
tar -xzf skein_0.4.0_darwin_arm64.tar.gz
mv ./skein ./skein-engine ./skein-hook ~/.local/bin/
skein version
```

Upgrading from v0.3? Read the [v0.4.0 upgrade steps](CHANGELOG.md#v040-9-december-2026) before the first start.

On Linux the same page has a `.deb` and an `.rpm`, which put all three programs in `/usr/bin`. On
a Mac, `skein-engine` needs macOS 15 or later. The binaries are not signed.

From source, with Go 1.27 or later (and Node, for the view's page):

```bash
git clone https://github.com/birdtable/skein && cd skein
go tool -modfile=tools/task.mod task build   # ./skein
go build -o skein-engine ./cmd/skein-engine  # with cgo, for DuckDB
```

`go install github.com/birdtable/skein/cmd/skein@latest` gives `skein` alone, without the
view's page, `skein-engine` or `skein-hook`: it plans and checks a roster but starts no agent, so install
from the release archive first. On Windows, use WSL: [docs/wsl.md](docs/wsl.md).

skein drives [Claude Code](https://claude.ai/code), tmux or [Superset](https://superset.sh),
git and gh. Install and sign in to those yourself. `cswap` is the Claude account switcher whose
usage skein reads, and `hatch` is the tool that arms a clone's git hooks (`hatch hook arm`).

## Quick start

Write a `skein.toml` in a git repository of its own, or let `skein init` write a starter. Replace
`acme` with your project's name and `acme/hq` and `acme/shop` with your repos. [The roster
page](docs/roster.md) says what each key is.

```toml
project  = "acme"
skein    = "0.4.0"
launcher = "tmux"
cap      = 2

[agents]
hub       = { kind = "lead", repo = "acme/hq" }
builder-2 = { kind = "builder", reports_to = "hub", repo = "acme/shop" }
```

Every command that changes something prints its plan and does nothing until you add `--apply`.
skein asks you to type no git: the first start that needs a repo clones it under skein's data
folder, each agent's start adds its worktree off that clone, and the folders a start uses are
marked trusted in Claude, so no trust dialog waits for you. Where a clone of a repo already sits
beside the roster's folder, `skein setup` suggests naming it under `[clones]` in machine.toml, so
the worktrees hang off it and nothing is cloned. With `trust_folders = false` in `skein.toml`,
`setup` lists instead a step for each clone: `you: trust it once: claude in <clone>, accept the
dialog, then /exit`.

What a first run prints, with the roster above in `~/acme-fleet`:

```console
$ skein check
ok  2 agents, 0 teams, 2 kinds, depth 2

$ skein setup                    # skein's Claude Code plugin, and the project registered
  would write      ~/.local/share/skein/plugins/claude-84ad0f36b21d/.claude-plugin/plugin.json
  # ... a line for each of the plugin's other files
  would register   acme  ~/acme-fleet/skein.toml, in the machine's database
  floor          skein would write the 151 bytes skein doctor prints to /Library/Application Support/ClaudeCode/managed-settings.json; machine.toml's [floor] write = true lets an applied setup write it
  the Engine is a login item: a reboot with nobody logged in leaves every fleet down until a login; auto-login, or the Engine under a user that stays logged in, is the person's choice

  needs you  dry run, nothing written
    skein setup --apply

$ skein up
  would start      the Engine  it does not answer on its socket, as skein engine start does
plan acme: 0 to start, 2 queued, 0 left as they are
  queued       hub                 its start is checked once the Engine answers, which --apply starts first  · home default (account unread)
  queued       builder-2           its start is checked once the Engine answers, which --apply starts first  · home default (account unread)
  warning: machine.toml has no [notify] ntfy: no notice reaches the operator (a dialog an agent waits on, a stall); set ntfy = "https://box.example.com/skein" under [notify]
  # ... and a note for each thing Claude Code does not do yet

  needs you  dry run, nothing started
    skein up --apply

$ skein up --apply --watch       # install the Engine as a login service and hand it the fleet

$ skein status --tree            # each agent and its state, as in the picture above

$ skein stop builder-2 --apply   # it commits and pushes, then its session closes
```

To stop the fleet: `skein stop --all --apply` stands every running agent down, leads last, and
refuses any that has unsaved work. `skein down --apply` takes the fleet off the Engine so it does
not come back at login; it stops no agent. `skein engine stop --apply` stops the Engine itself.

## What it does

- Checks the roster before it runs: `skein check` refuses a mistake at its file and line,
  and suggests the name you meant.
- Holds every start to the cap, the team's share, the kind's maximum, the project's phase, the
  machine's cap, free memory, free disk and the Claude account's usage. A start that doesn't
  fit is queued, and the plan says why.
- Briefs each session as it starts: its name, who it reports to, where it works, what the
  phase allows and how to reach the others.
- Reads each agent's state from Claude Code itself: its hook events, `claude agents --json`,
  then its session records. What it can't read is shown as unread, never guessed.
- Stops an agent only once it has stood down: committed, pushed and settled. A refused stop
  says what is unsaved. `skein park` closes an idle agent and keeps its worktree and
  conversation for its next start.
- Runs one Engine per user, `skein-engine`, as a login service (launchd `dev.skein.engine` on
  macOS, a systemd user unit on Linux). It runs each fleet's rounds in a worker of its own and
  keeps each fleet's record in a DuckDB database, with a hash-chained ledger `skein verify` checks.
  It starts at your login, not at boot; a fleet's worker applies its plan one round at a time.
- Gates an agent's pushes: a project's phase can hold them, and a commit that skips its hooks
  is refused. A gate that can't run refuses.
- Serves a read-only page of every project on `127.0.0.1:7420` from the Engine. `skein view`
  tells you where to open it: the fleet as a graph or a list, the messages between agents, and the
  fleet as it was earlier.

## How it works

`skein.toml` holds the roster and the project's defaults. What a kind of agent runs with (its
model, permission mode, allow rules, MCP servers) goes in `kinds/<kind>.toml`, one agent's
exceptions in `agents/<name>.toml`, and the machine's own limits in
`~/.config/skein/machine.toml`. Instructions sit beside each file as Markdown: `skein.md`,
`kinds/<kind>.md`, `agents/<name>.md`. Every file but the roster is optional, and skein ships
starter kinds `builder`, `e2e`, `lead` and `reviewer`. `skein config show <agent>` prints
what an agent gets and the file and line each value came from.

## Documentation

- [How skein works](docs/how-it-works.md): the files, the checks on a start, status,
  stand-downs and the Engine.
- [Commands](docs/commands.md): every command, and how a command finds its roster.
- [The roster](docs/roster.md): every key in `skein.toml`, each with an example `skein check` passes.
- [Configuration](docs/configuration.md): each file's keys, permissions, notices, the record
  and the machine's limits.
- [The view](docs/view.md): what `skein view` shows, with pictures.
- [Exit codes](docs/exit-codes.md), [launchers](docs/launchers.md),
  [the ledger's chain](docs/ledger-chain.md), [extending skein](docs/extending.md).
- [Releasing](docs/releasing.md), [what changed](CHANGELOG.md) in each release, and
  [contributing](CONTRIBUTING.md). Below 1.0, commands, flags and keys may change.

## Security

- skein never runs as root and holds no credential: it uses the git, gh and Claude logins
  already on the machine. The view listens on loopback alone, the Engine on a socket only you
  can reach.
- **The launchers.** `tmux`, `superset` and `claude --bg` host an agent's session. The ssh
  launcher, which machine.toml's `[launcher]` can name, is not usable yet: no start runs over
  ssh. [SECURITY.md](SECURITY.md) says what you trust with it.
- Report a vulnerability privately, as [SECURITY.md](SECURITY.md) says, never in a public issue.

## Licence

[Apache-2.0](LICENSE), with the [NOTICE](NOTICE) every archive carries.
