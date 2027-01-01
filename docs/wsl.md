# skein on Windows

skein runs on macOS and Linux. On a Windows machine there are two ways. The one every
release is tested for is WSL: skein runs as Linux, in a distro such as Ubuntu, and most of
this page is about that. The other is Windows itself, with [psmux](#windows-itself-through-psmux)
as its tmux, built from source and in no CI run yet.

In WSL two things go differently from a Linux machine: where skein is installed, and where
its files sit.

## Install in the distro

Open the distro's shell, not PowerShell, and follow the README's
[Installation](../README.md#installation) with the Linux archive, `linux_amd64` in place of
`darwin_arm64`, or `linux_arm64` on an Arm machine. The archive holds three programs, `skein`,
the Engine `skein-engine` and, from v0.8.0 on, `skein-database`, which keeps the
databases. The hook is `skein` itself under another name, which the `.deb` and `.rpm` install as
`skein-hook`. The README's `tar` line puts the programs in `~/.local/bin`; check it:

```bash
skein version
```

tmux, git, gh and Claude Code are installed in the distro too. A copy on the Windows side
is not on the distro's `PATH`.

## Keep the files in the home

Keep skein's state folder and every clone under your home in the distro (`/home/someone`),
never on a Windows drive (`/mnt/c`). A Windows drive is slow for git and its locks are
unreliable, and skein's history and index take their locks through flock. File
events do not arrive from it either.

`skein doctor` checks this and warns, with the fix beside each warning:

- `state folder is not on the distro's own disk but on <file system> (<path>), such as a
  Windows drive or a network share: its locks are slow and unreliable, and it has no
  inotify`. Set `XDG_STATE_HOME="$HOME/.local/state"` in `~/.profile`, with `HOME` under
  `/home`, and start skein again.
- `clone is not on the distro's own disk but on <file system> (<path>), such as a Windows
  drive or a network share: git and its locks run slow there, and file events do not
  arrive`. Clone it again under `~` and point `skein.toml` at the new folder.

doctor asks the system what holds each folder, so a drive mounted anywhere is found. Where
the system names a file system skein can't place, as WSL 1 does, doctor says that the
folder was not read and warns of nothing.

Nothing is refused: doctor warns, and a start goes ahead.

## Turn systemd on

The Engine, `skein-engine`, starts at login as a systemd user unit, which `skein engine enable`
installs, and WSL has systemd off until you ask. `skein doctor` asks whether
systemd runs, and says `systemd is off: the Engine's user unit cannot be installed` until you
add this to `/etc/wsl.conf`, a file only root may edit, and start WSL again:

```ini
[boot]
systemd=true
```

Then run `wsl.exe --shutdown` in Windows and open the distro's shell again.

Where systemd runs and does not run for your account, as in a shell opened through `su`, doctor
says that instead: open the distro's shell as that account (`wsl.exe -u <account>`). An answer it
could not read is said as unread, with why, and never as off.

Without systemd there is no login service to keep the Engine up. `skein fleet start`, `skein agent start`, `skein agent run`,
`skein agent pause` and `skein agent send` start the `skein-engine` beside `skein` where the Engine does not answer, as
on any machine with no unit installed ([How skein works](how-it-works.md#the-engine)), and it
runs until it is stopped or the distro stops. To watch it in a terminal, start `skein-engine` in a shell of its
own, such as a tmux window, where it runs until Ctrl+C. Nothing starts it again when the distro
starts: the next of those commands does.

`skein doctor` is the first command to run in a new distro: it names what is missing and
the line to paste.

## Windows itself, through psmux

Windows has no tmux. psmux is a tmux work-alike for Windows that installs a `tmux.exe`,
and skein's tmux launcher runs through it: with `tmux` on `PATH`, `launcher = "tmux"`
starts, lists, types into and closes sessions as it does on a Mac. The programs you build are not signed, so Windows may refuse to start them (Smart App Control). No release archive is built for Windows and no CI run tests it, so this is a build
from source, checked by hand against psmux v3.4.0. We would rather say that here than
have you find it out. Build all three programs, as the README's
[Installation](../README.md#installation) does from source, into one folder.

psmux differs from a Unix tmux in the ways below, and skein asks no question about the
system to find them. It looks at what the tmux does.

**How a session ended is unread.** tmux keeps a dead pane's exit status, and skein reads a
0 as an agent that finished and anything else as a crash. psmux v3.4.0 reports every dead
pane as 0. Before its first start skein runs one pane that exits 7 and reads it back; a
tmux that answers 0 still gets its sessions, each marked with the option `@skein-exit`,
and a marked session's 0 is read as unread, never as a clean end. So the plan says `its
process exited` with no code, and an agent that ended on its own is treated as any end
skein has no code for, unless skein's own log says it finished or was asked to stand down.
A status other than 0 is believed. A psmux release after v3.4.0 that reports the status
needs nothing from you: sessions started after the upgrade carry no mark.

**There is no `env` program.** On Unix a default-home agent starts through `env -u
CLAUDE_CONFIG_DIR`, because a tmux session inherits its server's environment. psmux hands
a session the environment of the command that made it, so where the machine has no `env`
skein leaves those words out and takes the variable out of the environment it runs tmux
in. The words that keep a session's files from being group-writable (`umask g-w,o-w`,
[commands.md](./commands.md)) are left out on Windows too, where a folder has no such bits.

**psmux keeps spare shells.** psmux v3.4.0 holds three idle shells in every server, and a
standby server with its own, so that the next window opens at once. skein's sessions run their
command and use none of them, and each is a server of its own, so skein runs `new-session` with
`PSMUX_NO_WARM=1`. A window opened beside a session starts its shell when it is asked for. A
session started before this keeps its spares until it is started again.

**A session with no label is listed by its name alone.** tmux prints the empty labels'
tabs and psmux v3.4.0 does not. skein reads the short line as a session it did not start,
lists it as one, and leaves it alone.

The tests never run the machine's tmux, psmux included: they run skein's stand-in, which
plays a tmux that hides the exit status when `SKEIN_FAKE_TMUX_PROBE=0`.

## Where skein's folders are on Windows itself

On Windows skein reads `LOCALAPPDATA` and none of the `XDG_*` variables, so setting
`XDG_CONFIG_HOME` there moves nothing. `skein doctor` prints each folder it uses.

| what | on Linux and macOS | on Windows |
| --- | --- | --- |
| `machine.toml` and the config folder | `~/.config/skein/` | `%LOCALAPPDATA%\skein\` |
| the state folder (the history, the agents' folders, the Engine's lock, log and socket record) | `~/.local/state/skein/` | `%LOCALAPPDATA%\skein\State\` |
| the cache | `~/.cache/skein/` | `%LOCALAPPDATA%\skein\Cache\` |
| the run folder | `$XDG_RUNTIME_DIR/skein/` | `%LOCALAPPDATA%\skein\Run\` |
| the data folder | `~/.local/share/skein/` | `%LOCALAPPDATA%\skein\` |

With `LOCALAPPDATA` unset it is `%USERPROFILE%\AppData\Local`. Wherever a page of these docs
says `~/.config/skein/machine.toml`, on Windows that file is
`%LOCALAPPDATA%\skein\machine.toml`.

**The Engine's socket is a named pipe.** Windows gives skein no Unix socket it can guard by a
folder, so `skein-engine` listens on `\\.\pipe\engine.sock-<16 hex digits>`, the digits made
from the path of the folder a socket would be in (the run folder's `engine`), and writes that name in the state folder's `engine\socket`, where
every command reads it. The pipe is made for your account and the system alone and a pipe
already at the name is never joined; a hook asks it only once the pipe's owner reads as your
account and the Engine's lock is held, which is what the socket's private folder and its mode
are on Unix.

**`skein job` uses the temp folder Windows gives.** A run's own folder is made in
`%TEMP%\skein`, and `TMPDIR`, `TMP`
and `TEMP` all name it for the run.

**Claude's Bash tool is Git Bash.** The folder of skein's `gh` shim is put on that shell's
`PATH` as it names a drive, `/c/Users/...`, and the shim is `gh.exe`: a link to skein where
your account may make one (Developer Mode, or an elevated shell), else a second name of
skein's own file with a marker beside it, `.gh.exe.skein`. Other POSIX shells on Windows
mount a drive elsewhere (`/cygdrive/c`, `/mnt/c`), and skein does not write the folder their
way.

**Where `skein agent attach` prints a line, it is for the shell you ran it from**: PowerShell, `cmd` or Git Bash,
as read from the processes above skein. Where the command needs a variable set first and the
shell has no `env`, the line says so in words.

## What is not there yet on Windows itself

- **No login service.** Nothing starts the Engine when you sign in, and it runs until the
  session of the console that started it ends. Start it from a shell with a clean
  environment: a session inherits what that shell had.
- **A shell in a job that lets nothing leave it starts no Engine and no session.** Sessions
  outlive the Engine because each is started outside their Windows jobs. Some
  hosts, a CI runner among them, hold what they start in a job that forbids that, and skein
  then starts nothing and says so. Use a terminal window opened from the Start menu.
- **The gate reads no PowerShell line**, so it refuses every PowerShell tool call. Agents
  use the Bash tool, which is Git Bash.
- **A Bash or Monitor command ends its lines with LF alone**, on every system. In a session
  skein started, one that holds a carriage return, or spells a tab, a line's end or a NUL as
  a control escape in `$'...'`, is refused before it runs.
- **How a session ended is unread on psmux v3.4.0**, as above. `skein doctor` cannot say so
  before a session has started.
- **A team's hook that is a script does not run.** skein starts a hook as a program, and
  Windows starts no script as one.
- **Start skein from PowerShell or `cmd`.** In Git Bash there is an `env` on `PATH`, so skein
  keeps its `env -u` words, and that shell rewrites an argument that begins with `/`.
- **Keep the clones and skein's folders under your profile on `C:`.** The top folder of
  another drive lets every signed-in account change it, and skein's folder check refuses
  what is under it.
