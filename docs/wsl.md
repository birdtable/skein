# skein on Windows, through WSL

skein runs on macOS and Linux, and Windows is not supported as a system. On a Windows
machine it runs inside WSL, as Linux, in a distro such as Ubuntu. Two things go
differently from a Linux machine: where skein is installed, and where its files sit.

## Install in the distro

Open the distro's shell, not PowerShell, and follow the README's
[Installation](../README.md#installation) with the Linux archive, `linux_amd64` in place of
`darwin_arm64`, or `linux_arm64` on an Arm machine. Put `skein` and `skein-engine` in
`~/.local/bin` and check it:

```bash
skein version
```

tmux, git, gh and Claude Code are installed in the distro too. A copy on the Windows side
is not on the distro's `PATH`.

## Keep the files in the home

Keep skein's state folder and every clone under your home in the distro (`/home/you`),
never on a Windows drive (`/mnt/c`). A Windows drive is slow for git and its locks are
unreliable, and skein's ledger and index take their locks through flock. File
events do not arrive from it either.

`skein doctor` checks this and warns, with the fix beside each warning:

- `state folder is on a Windows drive (<path>): its locks are slow and unreliable, and it
  has no inotify`. Set `XDG_STATE_HOME="$HOME/.local/state"` in `~/.profile`, with `HOME`
  under `/home`, and start skein again.
- `clone is on a Windows drive (<path>): git and its locks run slow there, and file events
  do not arrive`. Clone it again under `~` and point `skein.toml` at the new folder.

Nothing is refused: doctor warns, and a start goes ahead.

## Turn systemd on

The Engine, `skein-engine`, runs as a systemd user unit, which `skein up --apply --watch`
installs, and WSL has systemd off until you ask. `skein doctor` says `systemd is off: the
Engine's user unit cannot be installed` until you add this to `/etc/wsl.conf`, a file only
root may edit:

```ini
[boot]
systemd=true
```

Then run `wsl.exe --shutdown` in Windows and open the distro's shell again.

Without systemd there is no login service to keep the Engine up. `skein up`, `start`, `run`,
`park` and `send` start the `skein-engine` beside `skein` where the Engine does not answer, as
on any machine with no unit installed ([How skein works](how-it-works.md#the-engine)), and it
runs until it is stopped or the distro stops. `skein up --apply --watch` hands it the fleet and
says the Engine runs in a terminal; to watch it there, start `skein-engine` in a shell of its
own, such as a tmux window, where it runs until Ctrl+C. Nothing starts it again when the distro
starts: the next of those commands does.

`skein doctor` is the first command to run in a new distro: it names what is missing and
the line to paste.
