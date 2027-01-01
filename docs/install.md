# Installing and removing Skein

Skein needs [Claude Code](https://claude.ai/code), git, `gh` and a program that holds the agents'
sessions: tmux, [Paradev](configuration.md#paradev) or [Orca](configuration.md#the-orca-launcher).
Install those and sign in to them yourself.

## The archive

Take the one for your system from the [releases page](https://github.com/birdtable/skein/releases):

| System | Archive ends in |
|---|---|
| Mac, Apple silicon | `darwin_arm64` |
| Mac, Intel | `darwin_amd64` |
| Linux, x86 | `linux_amd64` |
| Linux, Arm | `linux_arm64` |

On a Mac, Skein needs macOS 15 or later.

```bash
curl -fLO https://github.com/birdtable/skein/releases/download/v0.8.2/skein_0.8.2_darwin_arm64.tar.gz
curl -fLO https://github.com/birdtable/skein/releases/download/v0.8.2/checksums.txt
shasum -a 256 -c --ignore-missing checksums.txt   # sha256sum on Linux
mkdir -p ~/.local/bin   # add this folder to your PATH if it isn't there
tar -xzf skein_0.8.2_darwin_arm64.tar.gz -C ~/.local/bin --exclude '*.md' --exclude LICENSE --exclude '*NOTICE*'
skein version
```

Keep everything the archive unpacks in the same folder. On a Mac the programs are links into
`skein-app/Skein.app`, so keep `skein-app` beside them and don't rename the app.

The programs aren't signed by a registered developer yet. macOS doesn't open a copy a browser
downloaded, so fetch it with `curl`.

## Updating

Run the same `tar` line with the new archive, then `skein engine restart`. Coming from 0.5 or older, read
"Before you update" in [v0.6.0's notes](../CHANGELOG.md#v060-23-december-2026) before the first start.

## Linux packages

The releases page also has a `.deb` and an `.rpm`, which put the programs in `/usr/bin`. The `.rpm`
comes without `skein-hook`. Everything works without it and uses more CPU. To go back with the `.deb` to
v0.8.1 or older, stop the agents first, because the older package lacks a program they use.

## Windows

Use WSL, where Skein runs as it does on Linux. You can also build it for Windows itself, which no CI run
tests. [Skein on Windows](wsl.md) covers both.

## From source

With Go 1.27 or later and a C compiler:

```bash
git clone https://github.com/birdtable/skein && cd skein
go tool -modfile=tools/task.mod task build     # the four programs, into the clone
go tool -modfile=tools/task.mod task install   # and onto your PATH: $GOBIN, or ~/go/bin
```

After an install over a Skein that runs, run `skein engine restart`. `task clean` removes what
`task build` made.

`go install github.com/birdtable/skein/cmd/skein@latest` gives you `skein` alone. It checks and plans a
roster and can't start an agent.

## Removing Skein

```bash
skein engine disable   # nothing starts at login again
skein engine stop      # Skein stops running
```

The second line is refused while agents run, and names them. Stop them first, or add `--with-agents`
to have each one save its work and stop.

Then remove the programs:

- **A package:** `sudo apt remove skein` or `sudo dnf remove skein`.
- **An archive or a build:** delete `skein`, `skein-engine`, `skein-database`, `skein-hook` and, on a
  Mac, `skein-app` from where you put them.

Your history stays in `~/.local/state/skein`, your settings in `~/.config/skein`, and the clones and
the agents' folders in `~/.local/share/skein`. Look for work you still want in that last one before you
delete it.
