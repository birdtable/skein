<p align="center">
    <picture>
        <source media="(prefers-color-scheme: dark)" srcset="docs/mark/skein-banner-dark.svg" />
        <img alt="skein" src="docs/mark/skein-banner-light.svg" />
    </picture>
</p>

<p align="center">
    <a href="https://github.com/birdtable/skein/releases"><img src="https://img.shields.io/github/release/birdtable/skein.svg" alt="Latest release"></a>
    <a href="https://pkg.go.dev/github.com/birdtable/skein"><img src="https://pkg.go.dev/badge/github.com/birdtable/skein.svg" alt="Go reference"></a>
    <img src="https://img.shields.io/badge/licence-Apache--2.0-blue" alt="Apache-2.0 licence">
    <img src="https://img.shields.io/badge/runs%20on-macOS%20%C2%B7%20Linux-4c1" alt="macOS, Linux">
</p>

skein runs a fleet's Claude Code agents from one file. You list the agents in `skein.toml`;
skein starts the ones that are missing, tells each session who it is and who it reports to,
holds starts to what the machine can take, and stops an agent only once its work is pushed.

<p align="center">
    <picture>
        <source media="(prefers-color-scheme: dark)" srcset="docs/images/app-fleets-dark.svg" />
        <img width="760" alt="skein's app on its Fleets screen: three agents that need a person first, then four fleets with how many of their agents run" src="docs/images/app-fleets-light.svg" />
    </picture>
</p>

`skein` opens the app: what needs you in every fleet, then the fleets. A fleet's own screen
lists who runs, those that wait for you first.

<p align="center">
    <picture>
        <source media="(prefers-color-scheme: dark)" srcset="docs/images/app-overview-dark.svg" />
        <img width="760" alt="A fleet's overview in the app: five agents run, the hub asks a question and a builder waits at a permission prompt" src="docs/images/app-overview-light.svg" />
    </picture>
</p>

`skein agent` prints the same fleet as a tree, each agent under its lead:

<p align="center"><img width="760" alt="skein agent: the reporting tree from the person at the top, the hub and a builder working, a builder waiting at a permission prompt, each other agent with the context it has used, and a session skein did not start" src="docs/images/status.svg" /></p>

## Installation

Download the archive for your system from the
[releases page](https://github.com/birdtable/skein/releases): `darwin_arm64`, `darwin_amd64`,
`linux_amd64` or `linux_arm64`. It holds `skein`, `skein-engine`, in a release
after v0.7.0 `skein-database`, and after v0.8.1 `skein-hook`, which must all sit in the same folder on
your `PATH`. On a Mac, from v0.8.1 on, they are links into `skein-app/Skein.app`, whose programs are named
Skein, Skein Engine, Skein Database and Skein Hook: keep `skein-app` beside the links, and don't rename the app.

```bash
curl -fLO https://github.com/birdtable/skein/releases/download/v0.6.6/skein_0.6.6_darwin_arm64.tar.gz
curl -fLO https://github.com/birdtable/skein/releases/download/v0.6.6/checksums.txt
shasum -a 256 -c --ignore-missing checksums.txt   # sha256sum on Linux
mkdir -p ~/.local/bin
tar -xzf skein_0.6.6_darwin_arm64.tar.gz -C ~/.local/bin --exclude '*.md' --exclude LICENSE --exclude '*NOTICE*'
skein version
```

The same `tar` line updates skein in place; then run `skein engine restart`.

Upgrading from 0.5 or older? Read "Before you update" in [v0.6.0's notes](CHANGELOG.md#v060-23-december-2026) before the first start.

On Linux the same page has a `.deb` and an `.rpm`, which put the same programs in `/usr/bin`, the `.rpm` without
`skein-hook`: its agents' hooks run `skein`, which does the same and costs more CPU. To go back with the `.deb` to
v0.8.1 or older, stop the agents first: their hooks run a program the older package doesn't have. On a Mac, `skein-database` needs macOS 15 or later. The programs carry no developer's certificate: macOS
doesn't open a copy a browser downloaded, so fetch it with `curl` as above. Windows may
refuse the unsigned programs you build there (Smart App Control).

From source, with Go 1.27 or later:

```bash
git clone https://github.com/birdtable/skein && cd skein
go tool -modfile=tools/task.mod task build     # the four programs, into the clone
go tool -modfile=tools/task.mod task install   # and onto your PATH: $GOBIN, or ~/go/bin
```

`skein-database` is built with cgo, for DuckDB, so you need a C compiler. After an install over a skein that
runs, `skein engine restart` has the new programs take over. `task clean` removes what `task build` made.

`go install github.com/birdtable/skein/cmd/skein@latest` gives `skein` alone, without
`skein-engine` and `skein-database`: it plans and checks a roster but starts no agent, so install
from the release archive first. On Windows, use WSL; Windows itself, with psmux as its tmux, is a
build from source that no CI run tests: [docs/wsl.md](docs/wsl.md).

skein drives [Claude Code](https://claude.ai/code), tmux, [Superset](https://superset.sh) or
[Orca](https://github.com/stablyai/orca), git and gh. Install and sign in to those yourself. `cswap` is the Claude account switcher whose
usage skein reads, and `hatch` is the tool that arms a clone's git hooks (`hatch hook arm`).

## Removing skein

```bash
skein engine disable   # nothing starts at login again
skein engine stop      # ends skein-engine, then skein-database
```

`engine stop` is refused while an agent runs, and names them: stop them first, or add
`--with-agents`, which stands each one down. Then remove the programs: `sudo apt remove skein`
or `sudo dnf remove skein` for a package, and for an archive or a build, delete `skein`,
`skein-engine`, `skein-database` and, on a Mac, `skein-app` from where you put them. Removing a package does not stop
a program that runs, so stop first. Your history stays in `~/.local/state/skein` and your
settings in `~/.config/skein`; delete them too if you want none of it.

## Quick start

Write a `skein.toml` in a git repository of its own, or let `skein fleet init` write a starter
and set this machine up for it. Replace
`acme` with your fleet's name and `acme/hq` and `acme/shop` with your repos. [The roster
page](docs/roster.md) says what each key is.

```toml
fleet    = "acme"
skein    = "0.6.6"
launcher = "tmux"
cap      = 2

[agents]
hub       = { kind = "lead", repo = "acme/hq" }
builder-2 = { kind = "builder", reports_to = "hub", repo = "acme/shop" }
```

A command does what it says when you type it. Add `--dry-run` to see what it would do and change nothing.
skein asks you to type no git: the first start that needs a repo clones it under skein's data
folder, each agent's start adds its worktree off that clone, and the folders a start uses are
marked trusted in Claude, so no trust dialog waits for you. Where a clone of a repo already sits
beside the roster's folder, `skein fleet init` suggests naming it under `[clones]` in machine.toml, so
the worktrees hang off it and nothing is cloned. With `trust_folders = false` in `skein.toml`,
`skein fleet init` lists instead a step for each clone: `you: trust it once: claude in <clone>, accept the
dialog, then /exit`.

What a first run prints, with the roster above in `~/acme-fleet`:

```console
$ skein fleet check
ok  2 agents, 0 teams, 2 kinds, depth 2

$ skein fleet init --dry-run       # skein's Claude Code plugin, and the fleet registered
  would write      ~/.local/share/skein/plugins/claude-84ad0f36b21d/.claude-plugin/plugin.json
  # ... a line for each of the plugin's other files
  would register   acme  ~/acme-fleet/skein.toml, in the machine's database
  the Engine is a login item: a reboot with nobody logged in leaves every fleet down until a login; auto-login, or the Engine under a user that stays logged in, is the person's choice

  done       dry run, nothing written

$ skein fleet init

$ skein fleet start --dry-run
  would start      the Engine  it does not answer on its socket, as skein engine start does
plan acme: 0 to start, 2 queued, 0 left as they are
  queued       hub                 its start is checked once the Engine answers, which this command starts first  · home default (account unread)
  queued       builder-2           its start is checked once the Engine answers, which this command starts first  · home default (account unread)
  # ... a warning while machine.toml sets no [notify] ntfy, and a note for each thing Claude Code does not do yet

  done       dry run, nothing started

$ skein fleet start                   # start them; skein's Engine starts what waits or falls from then on

$ skein agent                         # each agent and its state, as in the picture above

$ skein agent stop builder-2          # it commits and pushes, then its session closes
```

To stop the fleet: `skein fleet stop` stands every running agent down, leads last, refuses any
that has unsaved work, and nothing starts the others again.
`skein engine stop` stops the Engine itself,
and is refused while agents run
or a registered fleet can't be read.

## What it does

- Checks the roster before it runs: `skein fleet check` refuses a mistake at its file and line,
  and suggests the name you meant.
- Holds every start to the cap, the team's share, the kind's maximum, the fleet's phase, the
  machine's cap, free memory, free disk and the Claude account's usage. A start that doesn't
  fit is queued, and the plan says why.
- Briefs each session as it starts: its name, who it reports to, where it works, what the
  phase allows and how to reach the others.
- Reads each agent's state from Claude Code itself: its hook events, `claude agents --json`,
  then its session records. What it can't read is shown as unread, never guessed.
- Stops an agent only once it has stood down: committed, pushed and settled. A refused stop
  says what is unsaved. `skein agent pause` closes an idle agent and keeps its worktree and
  conversation for its next start.
- Runs one Engine per user, `skein-engine`, as a login service (launchd `dev.skein.engine` on
  macOS, a systemd user unit on Linux). It runs each fleet's rounds in a loop of its own and
  keeps each fleet's record in a DuckDB database, with a hash-chained history `skein fleet history --check` checks.
  It starts at your login, not at boot; a fleet's loop applies its plan one round at a time.
- Gates an agent's pushes: a fleet's phase can hold them, and a commit that skips its hooks
  is refused. A gate that can't run refuses.

## How it works

`skein.toml` holds the roster and the fleet's defaults. What a kind of agent runs with (its
model, permission mode, allow rules, MCP servers) goes in `kinds/<kind>.toml`, one agent's
exceptions in `agents/<name>.toml`, and the machine's own limits in
`~/.config/skein/machine.toml`. Instructions sit beside each file as Markdown: `skein.md`,
`kinds/<kind>.md`, `agents/<name>.md`. Every file but the roster is optional, and skein ships
starter kinds `builder`, `e2e`, `lead` and `reviewer`. `skein agent show <agent>` prints
what an agent gets and the file and line each value came from.

## Documentation

- [How skein works](docs/how-it-works.md): the files, the checks on a start, status,
  stand-downs and the Engine.
- [Commands](docs/commands.md): every command, and how a command finds its roster.
- [The roster](docs/roster.md): every key in `skein.toml`, each with an example `skein fleet check` passes.
- [Configuration](docs/configuration.md): each file's keys, permissions, notices, the record
  and the machine's limits.
- [Exit codes](docs/exit-codes.md), [launchers](docs/launchers.md),
  [the history's chain](docs/ledger-chain.md), [extending skein](docs/extending.md).
- [Releasing](docs/releasing.md), [what changed](CHANGELOG.md) in each release, and
  [contributing](CONTRIBUTING.md). Below 1.0, commands, flags and keys may change.

## Security

- skein never runs as root and holds no credential: it uses the git, gh and Claude logins
  already on the machine. The Engine listens on a socket only you can reach.
- **The launchers.** `tmux`, `superset`, `orca` and `claude --bg` host an agent's session.
- **The ssh launcher, opt-in.** machine.toml's `[launcher]` can name it, and it is not usable
  yet: no start runs over ssh. [SECURITY.md](SECURITY.md) says what you
  trust with it.
- Report a vulnerability privately, as [SECURITY.md](SECURITY.md) says, never in a public issue.

## Licence

[Apache-2.0](LICENSE), with the [NOTICE](NOTICE) every archive carries.
