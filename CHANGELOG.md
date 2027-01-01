# What changed

What changed in each release of skein, newest first, in plain words. A release is a tag on
main made by `make release`, built from that tag. Below 1.0, a feature raises the minor
number (v0.2.0) and a fix the patch number (v0.1.1). `skein version` says which one is
running, and a build no release reaches calls itself `v0.0.0-<commit>`.

Each change writes its own line in plain words as it is made (a change file, `changie new`),
and `make release` gathers them into the version's entry before the tag is made: what a
person running skein would notice, not the commit log.

## v0.8.2 (1 January 2027)

**To update on a Mac:** unpack with `tar`, over the old programs, then restart the Engine.

```bash
tar -xzf skein_0.8.2_darwin_arm64.tar.gz -C ~/.local/bin --exclude '*.md' --exclude LICENSE --exclude '*NOTICE*'
skein engine restart
```

There are four programs now: `skein-hook` is new. Keep it in the same folder as `skein`, `skein-engine` and `skein-database`. On Linux, replace the four together, then run `skein engine restart`. Agents that run stay up, and each takes `skein-hook` at its next start.

**What is new:** skein uses much less CPU when a fleet has a long history and many agents, and less memory. Three things cost the most and are mended: a scheduled check had the whole history read at every round, each `skein job` read a week of job runs, and the Engine kept agents' transcripts in memory.

Measured on Linux with 44 agents, 40,000 job runs, 100,000 lines of history and 1.2 GB of transcripts, on two machines. The left figure is v0.8.1, the right one is v0.8.1 with the first seven of this release's changes. Everything skein runs is counted, its hooks too.

| | First machine | Second machine |
|---|---|---|
| Busy: CPU, of one core | 105 to 44 % | 108 to 50 % |
| Busy: memory | 941 to 726 MB | 919 to 754 MB |
| At rest: CPU, of one core | 2.0 to 0.6 % | 2.6 to 0.7 % |
| At rest: memory | 944 to 731 MB | 924 to 760 MB |
| Starting a `skein job` | 2.1 to 0.1 s | 2.1 to 0.1 s |

The small hook program came after that and was measured by itself, on Linux. A tool call's hook takes 4.8 ms of CPU in place of 28.2 ms. The waits of 44 idle agents take about 93 MB together in place of about 470 MB.

**To go back to v0.8.1:** run `skein engine stop --back-to v0.8.1` first, then put that release's programs back and run `skein engine start`. Every row is kept. With the `.deb`, stop the agents first.

**Known limits:**

- The whole release has not been measured together yet, and no figure here is from a Mac.
- In v0.8.1, about one tool call in a hundred of a busy fleet waited over a second. The cause is mended here, but how long the slowest calls take now is not measured yet.
- The `.rpm` doesn't have `skein-hook`. Its hooks run `skein`, as before.
- What [v0.8.1's notes](https://github.com/birdtable/skein/blob/v0.8.2/.changes/v0.8.1.md) say was not tried on a real Mac still holds.

Proven with Claude Code 2.1.358. The hosted tests use a stand-in for Claude Code.

Coming from 0.6 or older, read [v0.7.0's notes](https://github.com/birdtable/skein/blob/v0.8.2/.changes/v0.7.0.md) first: your own files change with that update.

- Fixed: with busy agents, Skein Engine asks the database for less. Each turn an agent began or ended had it read the fleet's held notes, holds, notices and queue again, though none of them had changed.
- Fixed: on a busy Mac `skein agent` and `skein engine status` no longer hang, or miss the Engine's answer, while macOS is slow to list the machine's processes: the Engine waits half a second for the list, then answers without it and says so.
- Changed: the Engine no longer masks every queued job command again at each look at the job slots, or reads the roster's budgets again at each round while its files have not changed.
- Fixed: a database whose file did not open again after `skein-database` closed it, to give memory back or after a compaction, is tried again at the next request, at most once a second. Before, it answered nothing until skein was restarted. `skein doctor` and `skein-database`'s log name it and the reason, and what the Engine had to write is kept and sent again. Where a close never ends, `skein-database` ends, with the reason in its log, and the Engine starts it again.
- Changed: a turn's start or end no longer has the Engine read every binding of the fleet again. It keeps the row it wrote, and reads the list again only when a binding moved another way.
- Changed: Claude Code's hooks run `skein-hook`, a small program a release now carries beside skein, in place of the
  whole of skein. Each tool call of an agent costs less CPU and less memory. The README's `tar` line and
  `skein engine restart` are the whole update: an agent that runs goes on with the hooks it has, and takes the small
  program at its next start. Without `skein-hook` the hooks run skein as before, and the `.rpm` doesn't
  have it yet.
- Fixed: the `.deb` and the `.rpm` had a folder at `/usr/bin/skein-hook`, with a second copy of skein in it. The `.deb`
  now has the program `skein-hook` there, and the `.rpm` nothing. To go back with the `.deb` to v0.8.1 or older, stop
  the agents first.
- Fixed: `skein engine stop --back-to v0.8.1` sets the databases back to v0.8.1's layout.
- Fixed: a scheduled check that has been sent, or needs no note, is no longer looked up again by every round for the rest of the day, so a fleet with a long history no longer keeps the database busy over it.
- Fixed: starting a `skein job` no longer reads every job run of the last 7 days to learn how much memory the job needs. It asks for that one answer, so on a machine with a long history each start costs the Engine and `skein-database` far less. Looking up the run that proved a tree, and the runs that were slow for load alone, ask the same way. When the history can't be read, the job says so once and still starts, held only by the sizes in `machine.toml`. `skein job history` costs the Engine less too: it writes each run as JSON once, not twice.
- Fixed: reading the recent part of a fleet's history, as a round, the app's pages and `skein engine status` do, no longer reads the whole of it, so a fleet with a long history is quicker there and keeps the database less busy.
- Changed: a fleet at rest wakes the Engine about half as often. The Engine looked at the roster's files every 2 seconds and for a profile you might have asked for every second. Now the system tells it when one of them changes, and it looks by itself once a minute, or every 5 seconds for a profile. A change to `skein.toml`, `machine.toml` or a kind's file still takes effect within seconds. Where the system gives no such notice, it looks as often as before.
- Changed: Skein Engine keeps of each agent's transcript only what it needs to read on from where it stopped. The steps, messages and minutes it has put in the database are no longer held in memory too, nor the whole of a script whose first line names a step, so a fleet with many long sessions takes less memory.
- Fixed: `skein fleet usage` no longer reads every model call the fleet ever made to add up the tokens on its open items. It reads the calls of the sessions that worked on them, so it stays quick on a fleet that has run for months.
- Changed: Skein Engine lets go of what it keeps in memory of an agent's transcript once the session has been quiet for 15 minutes and the database holds all of it, and keeps about 32 MB at most of all of them together. A session that goes on later is read from where it stopped, never again from its start. The last minute of a session that ended is now in the database within minutes too, where before it waited for the session to go on or for Skein Engine to restart.
- Changed: an idle agent's wait for its next note is `skein-hook`'s, in place of a whole `skein` for each idle agent.
  It takes less memory, and starts `skein` only when something may have come. An agent that runs takes it at its next
  start.
- Fixed: every `skein` command starts sooner, and the Engine holds less memory while nothing happens. Both loaded a Markdown renderer as they started, which nothing in skein used. Measured on Linux without it, a command as small as `skein --version` takes 12 ms instead of 23, and the Engine at rest holds 5.7 MB less.
- Fixed: a tool call no longer waits while what the agents' transcripts say is written to the database. In a busy fleet that write takes seconds, and every hook waited behind it: about one in a hundred took over a second, and the slowest four to seven. Those writes now go beside the hooks' own.
- Added: `skein engine status`, and its `--json`, say where the Engine's own memory went: how much of its Go heap is idle, how much of that went back to the system, the size it next collects at, and the highest it has been since the Engine started.
- Fixed: `skein agent show`, `skein fleet list` and the app no longer have the Engine read a fleet's whole history for each look. They ask for the lines they show alone, so a fleet with a long history answers sooner and the Engine's memory stays lower.
## v0.8.1 (1 January 2027)

**To update on a Mac:** unpack with `tar`, over the old programs. The `mv` line of older notes fails, because skein now comes as an app with links to it.

```bash
tar -xzf skein_0.8.1_darwin_arm64.tar.gz -C ~/.local/bin --exclude '*.md' --exclude LICENSE --exclude '*NOTICE*'
skein engine restart
```

Keep `skein-app` in the same folder as `skein`, `skein-engine` and `skein-database`. On Linux, replace the three programs together as before, then run `skein engine restart`. Agents that run stay up. On a Mac, `skein-database` needs macOS 15 or later.

**What is new:** skein uses less CPU and less memory than v0.8.0, busy and at rest.

| On Linux, skein's programs together | v0.8.1 | v0.8.0 | v0.7.0 |
|---|---|---|---|
| 44 busy agents, 17 days of history, two runs: memory | 269 and 255 MB | 616 and 615 MB | 576 and 595 MB |
| 44 busy agents, 17 days of history, two runs: CPU, of one core | 9 and 8 % | 14 and 12 % | 18 and 18 % |
| 44 busy agents, 3 days of history: memory | 244 MB | 289 MB | 266 MB |
| 44 busy agents, 3 days of history: CPU, of one core | 9 % | 13 % | 19 % |
| A fleet at rest, two runs: memory | 158 and 158 MB | 172 and 176 MB | 142 and 145 MB |
| A fleet at rest, two runs: CPU, of one core | 0.29 and 0.41 % | 0.35 and 0.47 % | 0.36 and 0.50 % |

All of this was measured on Linux. No memory was measured on a Mac, and one of the changes, by which a quiet database gives memory back, acts on Linux only.

skein's programs also have names and an icon of their own now: Skein, Skein Engine and Skein Database. The commands you type stay the same.

**To go back to v0.8.0:** run `skein engine stop --back-to v0.8.0` first, then put that release's programs back and run `skein engine start`. Every row is kept. `--back-to v0.7.1` and `--back-to v0.7.0` work the same way; those two have no `skein-database`, so take it away. On a Mac, the older Engine runs without its login item until you next log in.

**Not tried on a real Mac:** our tests use a stand-in for the system's own tool here.

- `skein engine restart` moving the Engine's login item into the app, and `skein engine stop --back-to` moving it back. If the move fails, the command says so and the Engine still starts.
- How the names and the icon look in System Settings and Activity Monitor. The login item may still be listed there as `skein-engine`.

**Known limits:**

- At rest, skein still uses 10 to 20 MB more memory than v0.7.0 did, measured on Linux.
- Those in [v0.8.0's notes](https://github.com/birdtable/skein/blob/v0.8.1/.changes/v0.8.0.md) still hold, but for its memory figures.

Coming from 0.6 or older, read [v0.7.0's notes](https://github.com/birdtable/skein/blob/v0.8.1/.changes/v0.7.0.md) first: your own files change with that update.

Proven with Claude Code 2.1.358. The hosted tests use a stand-in for Claude Code.

- Fixed: the Engine costs less in a large fleet. Each round looked up every session's process again for every agent, so a fleet of 44 made about 2,000 lookups; it now looks up each agent's own.
- Fixed: a finished tool call costs the Engine less. The patterns that clear secrets from a tool's output were compiled again for every call; they are now kept until the roster changes.
- Fixed: the Engine takes less memory in a busy fleet. The day of events it keeps for its rounds held room for about a third more events than it had; it now keeps an eighth at most.
- Fixed: a fleet's round no longer waits on git. After an agent's turn ends, its folder's unsaved work is read beside the rounds, so a round on a busy fleet ends sooner, and what the fleet view shows still comes as soon as git has answered.
- Fixed: the first status read after skein-database starts no longer holds eight days of a fleet's events in memory to pick each session's latest; it now picks them first and reads only those.
- Fixed: the Engine reads and checks the file that says where the database listens once for each connection, where it did so for every call.
- Fixed: `skein-database` takes less CPU for each event, decision and agent's state it stores. It had DuckDB read and plan many of the same statements again each time.
- Changed: a backup or a compaction builds its copy in 256 MiB of memory instead of up to 1 GiB, so the start of a fleet with a large history no longer takes over a gigabyte for some seconds. A copy that doesn't fit is begun again with up to 1 GiB.
- On Linux, systemd shows the Engine's service as "Skein Engine". Where the Engine starts at login, the next
  `skein fleet init` writes the new text, and the Engine that runs goes on.
- Changed: once a fleet's whole history has been read, as at its first round, by a sweep or by a backup, `skein-database` gives the memory of that read back instead of keeping it for as long as the fleet runs.
- Fixed: `skein engine stop --back-to v0.8.0` now sets the databases back to v0.8.0's layout.
- On a Mac, skein comes as an app, `skein-app/Skein.app`, whose programs are named Skein,
  Skein Engine and Skein Database. What you type stays the same: `skein`, `skein-engine` and
  `skein-database` are links into it, so keep `skein-app` beside them. Install and update with the README's
  new `tar` line; the old `mv` line fails on an update. The Linux packages carry the names and the icon too.
- The app, `skein agent`, `skein engine status` and `skein doctor` call skein's parts "Skein Engine" and "Skein Database". The files, the commands and the names of JSON fields are as they were; a reason inside a JSON field says the new names.
- After the update to this release, `skein engine restart` moves the Engine's login item to the program
  named Skein Engine in `Skein.app`, and `skein engine stop --back-to` moves it back.
  It also removes the login item `dev.skein.view`, which ran a command skein no longer has.
- Fixed: a session just started, resumed or woken is no longer reported as "hook not firing" before its first hook event. It has 30 seconds to report one; a hook that never fires is still reported, that much later.
## v0.8.0 (1 January 2027)

Replace `skein`, `skein-engine` and the new `skein-database` together, in one folder, then run `skein engine restart` right away. It brings your databases to this release's layout, each copied first, and starts the new Engine. Agents that run stay up. On a Mac, `skein-database` needs macOS 15 or later, as `skein-engine` did.

**What is new:** one small program, `skein-database`, is now the only one that opens skein's databases. The Engine and your `skein data` commands ask it. What was stored stays stored if the Engine ends or is updated. While the Engine runs, a write `skein-database` has not confirmed is sent again and kept once; a hook's event stays on disk until it is stored.

With a fleet at rest, skein's two programs together use about a quarter less CPU than v0.7.0 did, and 20 to 25 MB more memory. With 44 busy agents and three days of history, skein's two programs together use about 30 % less CPU than v0.7.0 did, and about 20 MB more memory. Memory is next, in v0.8.1.

**To go back to v0.7.1 or v0.7.0:** run `skein engine stop --back-to v0.7.1` first, or `--back-to v0.7.0`, then put that release's programs back and run `skein engine start`. Every row is kept. Both refuse the databases if you swap the programs without it.

**Known limits:**

- On Linux, `skein-database` ends when your last login session ends, unless lingering is on (`loginctl enable-linger`).
- If one write hangs while `skein-database` still answers, nothing ends it by itself. `skein engine restart` ends both programs and starts them again.
- If the Engine is stopped while `skein-database` can't be reached, the writes it had not confirmed are lost. The stop says how many.
- If the Engine is killed in the moment between storing a decision and answering, and your rules changed in between, the history can say something else than the agent was told.

Coming from 0.6 or older, read [v0.7.0's notes](https://github.com/birdtable/skein/blob/v0.8.0/.changes/v0.7.0.md) first: your own files change with that update.

Proven with Claude Code 2.1.358. The hosted tests use a stand-in for Claude Code.

- Where the launcher cannot be asked once more for a running agent its first list did not hold, the plan says
  what runs is unread, not that the agent runs outside skein's launcher.
- A config, git or phase file removed while skein reads it is no longer kept as if it still stood: the next command reads again.
- `skein data export` leaves a line in the fleet's history, `exported`, with the tables, the rows and the folder it wrote, or what failed.
- Fixed: the app says "1 session record" where one could not be read, as `skein agent` does, and no longer "1 session records".
- The history no longer misses a line of the Engine's own, such as what a sweep deleted, when a command writes to the same history at that moment.
- `skein warm --apply --again` is refused as every other line with that flag is: `--apply is gone: the command acts without it, and --dry-run previews`. 0.7 still took it, for an Engine of 0.6 left running through an update. If you update straight from 0.6, run `skein engine restart` before you start an agent.
- When skein tidies a database's file, it now puts the smaller file in place only once no tool call or command waits for that database. Before, one that already waited could wait for that step too.
- Fixed: the app says unknown for an agent whose session may still run while no record of it could be read, as `skein agent` does, and no longer how its last run ended.
- Fixed: `skein agent` says unknown, and why, for an agent whose last session has ended while the fleet's history holds no start of it, as the app does, and no longer not started.
- Fixed: `skein agent` said `not started` of an agent that had run before the fleet's history began, while the app said `unknown`. Both now go by the session it was bound to, its transcripts and the history, and say in the same words that how its last session ended is not known.
- Fixed: the app says exited for an imported agent whose session its person ended, with the same note as `skein agent`, and no longer stopped unexpectedly.
- Fixed: the app and `skein agent` say one figure for how full an agent's context is. The app takes it from what skein keeps of the agent, as the last round read it, and no longer counts it from the transcripts itself.
- A database whose settings could not be read is swept within two minutes of the file being put right, not a whole `sweep_every` later.
- Changed: `skein agent` and the morning report no longer ask tmux or Superset about an agent that sits at Claude's trust dialog. They show what skein-engine's last round heard. If skein-engine is down, or has read no round for a few minutes, such an agent reads `unknown` with the reason, and one whose process ended still reads as ended.
- Deleting old history holds up a command or a tool call for about a tenth of a second at most on a busy Mac, where it was over half a second.
- One backup or compaction runs at a time, so together they take no more than 1 GiB of memory, however many fleets there are.
- A database whose rows hold between about 512 bytes and 4 KiB each is backed up and made smaller within its default memory. The copy could run out of memory, and fail a write made beside it.
- A start and its dry run no longer end in two notes about what Claude Code is not known to do whole (messaging, a shared MCP server), which nobody could act on. `skein doctor` says them.
- A database's compaction no longer holds writes past its limit of 150 ms: a final step that would run longer is cut short there, and the file is left as it was.
- Fixed: a session that is up and has had no turn yet reads `idle` in the app, as it does in `skein agent`. The app said `starting` until its first turn, for as long as nobody wrote to it.
- Fixed: the app and `skein agent` say the same of an agent whose session ended or has not begun. The app now tells one that exited by itself, one still starting and one waiting at a dialog in its pane from one that crashed, and says unknown, with why, when the pane has not been read.
- Changed: skein-engine no longer reads the folders of agents that are down every few minutes. It reads each one after the agent's last turn, and `[sweep] restart` goes by that. A command reads the folder itself where skein-engine has not since the agent's last run, at most 8 folders, and the plan names each agent whose folder was not read. If you push an agent's work by hand while it is down, skein may start it once more for that work.
- Changed: every archive, `.deb` and `.rpm` carries a third program, `skein-database`. Keep it in the same folder as `skein` and `skein-engine`.
- Fixed: the app and `skein agent` now say `queued` and `starting` of the same agents. The app says `queued`, with the reason and since when, of a start skein-engine holds, and of a failed background session that is about to start again. Both let the pane speak before the hold: an agent waiting at a dialog reads `waiting on you`, not `queued`.
- A database whose rows hold more than 4 KiB each is backed up and made smaller within its default memory. The copy could run out of memory, and fail a write made beside it.
- An export of a database whose rows hold about 2 KiB each no longer runs out of its default memory.
- A fleet let go or restored while its database is swept waits until the sweep has written its ledger line. The database could close between the two, and rows were gone with no line that says so. An Engine that stops in the middle of a sweep writes the line too.
- Changed: `skein engine stop` also ends skein-database, once the Engine has ended, and says so. `skein engine restart` ends both too and starts them again, so a restart ends a write that hangs, and where skein-database can't be ended it names the process and starts no Engine. `skein doctor` now checks both programs: it names one that is missing beside `skein`, one that runs from another release with the command that mends it, and one that runs outside its lock.
- Fixed: `skein data restore` no longer forgets an agent you stopped after the backup was made: it stays stopped in the restored database, and the `gap` line in the fleet's history names it. Where the replaced database can't be read, the line says so. A restore whose line can't be written now changes nothing.
- Fixed: after `skein data restore`, what was queued when the backup was made is no longer shown or counted as waiting. The `gap` line in the fleet's history names each piece with its agent and when it was queued, and the command prints that line. A round queues again each start the fleet still needs.
- Added: `skein doctor` says each database's record version and how many tables and views it holds, read from the database while the Engine holds it open. One that is not open is said to be not open.
- Fixed: after `skein data restore` an agent is no longer given a note a second time that it took since the backup, and a note sent since the backup still reaches it. Where the replaced database can't be read, no note of the backup is delivered, and the `gap` line in the fleet's history names each with who sent it, to whom and when.
- Added: before an update changes a database an older skein wrote, skein keeps a copy of it beside it, and puts the copy back if the change fails. The copy just made and the newest other stay.
- On a slow machine a tool call could wait a third of a second, or longer, while skein-engine deleted a fleet's old rows. Each delete is now a quarter of the size, 250 rows or 2,500 pieces of large content, and a tool call waits for one of them at most.
- Changed: after an upgrade, `skein engine restart` brings the databases to the new release's layout before it starts the new Engine, each copied first. If one can't be changed, the new Engine isn't started, and the command names the database and why. Replace `skein`, `skein-engine` and `skein-database` together: `skein-database` makes the change.
- Fixed: `skein data restore --machine-db`, where nobody is there to answer, names the line to run with `--machine-db`. It named `--machine`, which the command refuses.
- New: `skein engine stop --back-to v0.7.1`, or `--back-to v0.7.0`, sets the databases back to that release's layout, so you can put its programs back after an upgrade. Every row is kept, and running agents stay up. Run it before you replace the programs: both refuse databases this release has changed.
- The app's Disk row shows what `skein prune` would free and why it keeps each other folder, and can delete it for one fleet. Keeping everything is selected.
- A write skein-database refuses is named by doctor and status for a day, not only held in memory.
- Under systemd, `skein-database` starts in a scope of its own, so stopping or restarting the Engine's unit no longer
  ends it. Where it can't leave the unit (no `systemd-run`), it starts inside it and its log says why.
- An Engine started from a low-priority command, such as inside a heavy job, now runs at the ordinary priority, not below the builds.
- Changed: `skein data`, `skein data backup`, `skein data export` and `skein data restore` need no Engine. They ask `skein-database`, the program that keeps the databases, and start it where it isn't running. A backup now takes every fleet's database on this machine, not only those of the fleets the Engine runs. An agent's backup and export are refused, as its restore was.
- Fixed: transcript rows lost to a crash or a restore are read again, an unchanged file's too.
- Changed: `skein-database` alone opens skein's databases now, and `skein-engine` asks it for every read and write. The Engine starts it, starts it again where it ends, and sends what it had not confirmed once more, each write kept once. A change to `[store]` in machine.toml takes effect when `skein-database` next starts: `skein engine restart` does it.
- Fixed: a push, or any other shell line, is refused 5 seconds before its hook gives up when `skein-database` hasn't confirmed the decision by then. It used to wait until the hook gave up, and the record could go on saying allow for a call that was refused; a deny now follows it.
- Fixed: after an upgrade into another folder, as Homebrew makes, or after going back a release, the new Engine ends the `skein-database` the release before left running and starts its own. What it had to write waits for that. Where the old one can't be ended, the Engine's log says which process to end.
- v0.7.1's two fixes are in this release too: tool calls refused in bursts while the Engine was up, and a failed call to the Engine told as a late one.
- `skein doctor` counts the tool calls the Engine gave no answer to, those whose call failed too, and no longer says of all of them that the answer was late.
- Fixed: on Linux, skein looks up your account's group once each time it loads a fleet's config, and no longer again for every file it reads. Each file's owner and mode are checked at every read, as before.
- Fixed: skein-engine asks `skein-database` far less while a fleet runs. What the fleet's agents, launches, configs, held notes and holds are is asked once for the whole fleet, and again only after one of them changed.
- Fixed: skein-engine no longer asks `skein-database` for the list of fleets, the machine's room, the start queue and the open notices over and over. Each is asked for once, and again only after one of them changed.
- Fixed: a fleet at rest no longer reads its config files again every minute. skein still checks each file's owner and mode, and those of the folders above it, as often as before, and reads the files again when one changes.
- Fixed: skein-engine no longer asks `skein-database` for the end of the ledger, the hook events and the job runs several times a round. Each is asked for once, and again only after one of them changed.
- Fixed: a fleet at rest no longer writes down its round's timer at every round, only when how often it runs changes. `skein engine --json` says what each round asked of `skein-database`, by name, so a round that asks too much can be seen. A write that `skein-database` did not answer is tried again each minute, where before it waited until skein-engine asked for something else.
- Fixed: a round of a fleet where nothing changed asks `skein-database` nothing, however many agents the fleet has: it only writes its own line in the ledger. skein-engine adds each line it writes to the end of the ledger it already holds, where before it asked for that line again at the next round.
- Fixed: a busy fleet costs less. What a tool call leaves behind is stored once: before, two parts of skein-engine often read the same event at the same moment and both stored it, which could also have the fleet planned a second time after a turn. And `skein-database` no longer works out anew, at each write, the statements it runs most.
- Fixed: a busy fleet costs less again. For each thing a tool call left behind, `skein-database` first looked for the same thing among what it was storing, which was most of its work. It now stores it at once and looks only where it turns out to be there already.
## v0.7.1 (31 December 2026)

A hotfix for v0.7.0: the Engine could refuse a fleet's tool calls in bursts, for minutes at a time, while it was up.

Install `skein` and `skein-engine` together, then run `skein engine restart` right away: the fault is mended once the new Engine runs. Where start at login is off nothing starts it by itself, and every tool call of your agents is refused until you do. Agents that run stay up. Your databases and your own files don't change, so to go back you put v0.7.0's programs back and restart the Engine.

Coming from 0.6 or older, read [v0.7.0's notes](https://github.com/birdtable/skein/blob/v0.7.1/.changes/v0.7.0.md) first: your own files change with that update.

Proven with Claude Code 2.1.358. The hosted tests use a stand-in for Claude Code.

- A fleet's tool calls could be refused in bursts, for minutes at a time, while the Engine was up, and a start fail to be
  planned ("Current transaction is aborted"). A caller that gave up at the wrong moment left the fleet's database on a
  transaction nobody ended, and whoever came next met it. Such a connection is now closed and never used again.
- A tool call refused because the call to the Engine failed says so and names the error, with the new reason
  `engine_failed`. It used to say that the Engine didn't answer in time, `engine_slow`, which now means only that.
## v0.7.0 (31 December 2026)

Install `skein` and `skein-engine` together, then run `skein engine restart` right away. The old Engine ends by itself soon after its program is replaced. Where start at login is off nothing starts the new one, and every tool call of your agents is refused until you do. Agents that run stay up.

This release ends the old spellings that 0.6 still took, so your own files change with the update:

- In `skein.toml`, `project =` becomes `fleet =`. 0.6 reads both, so change it before you install.
- `--apply` goes from your roster, cards and skills once 0.7 is installed, not before: in 0.6 an agent's command still needs it. `skein fleet check` lists the lines that have it.
- A script or a hook that says `SKEIN_PROJECT` says `SKEIN_FLEET`.

Coming from 0.5 or older, read "Before you update" in [v0.6.0's notes](https://github.com/birdtable/skein/blob/v0.7.0/.changes/v0.6.0.md) first.

Proven with Claude Code 2.1.358. The hosted tests use a stand-in for Claude Code, and its session list was read live on that version.

- skein now builds with go-proc v0.57.0.
- On Windows a program started in a `skein job NAME --detach` run may leave the run, as a session host does, and runs on after it. `skein job stop` does not end what left: its own stop does.
- The GUI guard reads whether the screen is locked and in use on Windows too, and starts no program for it on macOS. Its record says whether a person used the machine within `idle`, not how long ago. What the system does not say is recorded as unread and holds no call.
- A command the Engine applies no longer asks git about the folder of every agent that is down. It uses what the fleet's rounds read, and reads at most 8 folders anew. With 86 agents down, each such command started 567 git programs; now it starts none while what the rounds read still stands. A folder read as clean is not read again for 30 minutes, instead of 5, while its git files stay as they are. So an edit made by hand in a down agent's folder, and not staged, can take up to 30 minutes to count for a `[sweep]` restart. A stop still reads the folder as it acts.
- Changed: the push gate and the roster's deny rules judge more of what a command line runs, and the gate reads more of what decides which repository a push goes from. Where a push could be refused, a line whose text does not say what it runs is refused too.
- Changed: the push gate no longer refuses some lines that only have the word push in them, such as a compiler's output file or a script's argument.
- A paused agent gets its one-shot check at its time: where the session that set a `CronCreate` check, not recurring, is not running when it is due, skein holds a note with its prompt and when it was due. A stand-down, a stop or `CronDelete` drops it, and a check set more than a day ahead is not sent.
- `skein fleet start -n` and the fleet's loop say why an idle agent with no Remote Control link is not linked again where an account is unread.
- `skein agent send` says the note is posted, and exits 0, as soon as the note is stored. It no longer waits for a round, a start or a stop of the fleet, and no longer reads as refused when the note is in the inbox. Where the agent can't read the note yet, the last line says why and where it waits, an open account dialog in Claude Code among the reasons. An idle agent that doesn't take a note is paused and resumed with it at once, not at the fleet's next periodic round.
- skein started under umask 0002, a Debian login's, no longer makes group-writable clones, worktrees or folders. Its programs take write from the group and from others as they start, and a stricter umask stays. What a command run through `skein job` makes is narrowed too. Folders made before stay as they are: `skein doctor` names them with the command that mends them.
- skein knows Claude Code's "This session belongs to another account" dialog by its other choices too, so it types nothing into it on a narrow pane where the title is broken over two lines. `skein agent` and `skein doctor` say to answer that dialog first, where they said to type `/remote-control` into it.
- Changed: one deny rule holds its command in more places, so a roster need not list each way to run it. Quoted text that nothing runs still passes. A script that can't be read is judged as a line that can't be read is.
- Fixed: a `skein fleet start` run while the Engine's own round started the same agents said "nothing was started". It now says which agents were started while it was planned.
- **`skein fleet remove` waits for the fleet's agents.** It is refused, exit 5, while any of them runs, and names each. Before, the fleet left the list and its agents ran on.
- `skein agent run` of a kind the fleet does not declare, and `skein agent add` with a kind's name it can't take, name the command that lists the kinds: `skein kind`.
- `skein agent show` and `skein kind show` now say `skein's default` beside `context_warn` and `context_window` when no file sets them, as every other value says where it came from. `--json` lists the same two sources.
- `skein job` waits for free memory too, not only for a slot: `waits for memory: 3.1 GB free, needs 5.0`. What a run needs is what the job's last runs used, or `memory = "5G"` on the job in machine.toml. While no other run holds a slot, a run always goes.
- A `skein job` run ends when the process that started it is gone, and frees its slot. Before, it could go on for minutes for nobody. A run started with `--detach` goes on.
- On Windows `skein doctor` names Claude's managed settings file, and with `[floor] write = true` `skein fleet init` and `skein fleet start` write it where you have the rights to its folder; otherwise they say a person must place it.
- The note that an agent is near its context limit goes to that agent alone. Its lead hears of it only when it is past its limit, or has not compacted 30 minutes after its warning, and then once an hour at most. It is not pushed to the operator. A fresh session is no longer warned with the context figure of the session before it.
- **Change who leads whom with a command.** `skein team update shop --lead builder-2` gives a team that is there another lead, and `skein agent update web --lead shop-lead` changes who one agent reports to. Both say what they change first, and refuse a lead who would end up under the agent it leads. `skein team show shop` is one team: its lead, its agents and its share.
- **See one agent whole.** `skein agent show hub` now starts with what the agent does: its status, since when it is up, how full its context is and its account. Its config follows, then the last 20 tool calls of its session. What can't be read says unread.
- **Read the brief an agent is given.** `skein agent brief hub` prints it. The list of token sizes it printed before is `skein agent brief hub --size`.
- **A changed config is no longer a failure.** `skein agent diff hub` exits 0 whether or not the config changed since the last start, and `--json` says which in `differs`. It exits 4 when no start was recorded.
- `skein prune` no longer asks git about the same old repository every time. One with nothing to commit and commits no remote holds is read once, then again only after its files under `.git` or a remote's branches change. Reading one took about 7 git programs. It is still kept, and the plan now says how many repositories are kept for that reason.
- Fixed: on Windows, `skein job --shell` with a `SHELL` such as `bash.exe` said skein runs a command only through a shell like sh. It now says `--shell` is not offered on Windows, and to put the command in a script.
- The Engine no longer reads a fleet's last day of events from its database again each round. It keeps the day in memory and reads only what came since. On a busy day of 100,000 events that read took 0.55 seconds and passed 560 MB through memory each round, and now takes 4 milliseconds. The day kept takes about 75 MB while the fleet's loop runs. The checks for a waiting or stalled agent no longer copy the events of an agent that restarted that day.
- **Start or pause several agents in one line.** `skein agent start a b c` and `skein agent pause a b c` take each agent on its own, so one that must wait or is refused holds back no other, and the last line counts them. `--team core` does it for a whole team: a start takes the lead first, a pause takes it last.
- **See why an agent would or wouldn't start.** `skein agent start builder -n` lists each check a start makes and what it read, in the order they are asked: the cap, the team's share, the kind's max, the phase, the machine's cap, memory, disk, the account, the session's holder and the worktree's setup.
- Under Orca on Linux an agent starts: skein no longer refuses a terminal because Orca keeps a process of its own between its terminal host and the shell.
- Under Orca on Linux an agent starts again after a restart of the machine: skein closes the tab Orca brought back with no shell in it, where it refused every start until a person closed the tab.
- **`--apply` is gone.** A command acts when you type it, and `--dry-run` (or `-n`) shows what it would do. A line that still has `--apply` is refused with exit 2, for a person and an agent alike, and runs nothing: `--apply is gone: the command acts without it, and --dry-run previews`. An agent's line no longer needs it.
- **`skein fleet check` finds `--apply` in your own files.** It names each line of your roster, your cards and your skills that still writes it, so you can take it out before an agent types it. skein's own briefs and skills no longer write it.
- **A deny rule that names `--apply` still holds.** One written to stop `skein agent stop` where it carries `--apply` now stops the command typed without it too. One on any `skein` command that carries `--apply` now holds every `skein` command, so narrow it if you meant less.
- `skein agent attach` from outside tmux shows the keys that bring you back in the session's status line, where the line printed before it was covered at once.
- **The command names 0.6 renamed are unknown commands.** Their one release of refusals is over, and help no longer lists them. Where one of today's commands does what the old one did, the answer still names it: `Did you mean agent pause?`. The old flags `--project` and `--park-first` are unknown flags. `skein fleet check` still finds every old name in your roster's files, and a deny rule on one still holds.
- **A mistyped command is named before its flags.** A line that starts with no command of skein's is answered with that word, where it was answered with the flag behind it.
- **`skein.toml`'s `project` key is refused.** It has been `fleet` since 0.6, which still read the old one with a warning. Write `fleet = "acme"` where the file says `project = "acme"`, before you update: until then every command that reads the file stops on that line and says so.
- **`SKEIN_PROJECT` is refused, and no session carries it.** It has been `SKEIN_FLEET` since 0.6. Set `SKEIN_FLEET=acme` where a script or a hook of yours sets or reads `SKEIN_PROJECT`. A session started by 0.5 or earlier carries only the old name: stop it and start it again before you update, or its hooks don't know whose it is. An agent that names another fleet with `SKEIN_FLEET` still counts as its own fleet's agent.
- Fixed: the push gate took the `+1` of `pushd +1 && git push` for a folder's name, and refused the push because that folder isn't there. It still refuses it, and now says the line's text alone does not give the folder. On Windows it names a folder reached by `..` without the dots: `C:/work/other`, not `C:/work/me/../other`.
- skein reads Claude Code 2.1.358 as tested: its interactive sessions have the keys and types of 2.1.355, so `skein fleet show` and `doctor` no longer call a machine that runs it untested.
- **Messages and docs say history where they said ledger.** What skein took and refused is the fleet's history, as `skein fleet history` names it: a refusal now reads `the history is unread`, and a round's reason reads `changed: the history`. A script that matches the old words in the output has to change. The keys in `--json`, the file names and `docs/ledger-chain.md`'s address stay.
- **A stopped agent is said to be stopped.** A plan, a send and `skein agent` say `stopped by skein agent stop at 10:43`, and an agent that is off is left off. "Held" is only for a note that waits. A script that matches the old words in the output has to change.
- **The Engine's rounds have one name.** The Engine's log and the messages say `the rounds started` and `the fleet's next round`. A script that matches the old lines has to change.
- **An agent started while skein is being updated still gets its setup step.** For a moment after an update the Engine of 0.6 still runs, and it starts that step with `skein warm --apply --again`. That one line is taken. Every other is refused: `--apply is gone: the command acts without it, and --dry-run previews`.
- **A fleet the Engine gave up on says so.** Status and `skein fleet start` say `the Engine stopped keeping acme after it ended 5 times` where they said its loop was held. An agent past `restart_max` reads `not started again`, a dry run says a start `would wait`, and an Engine a person stopped isn't running, not down.
## v0.6.6 (30 December 2026)

`skein agent` answers in about 3 s on a computer whose processor is full, a clean stop no longer holds up its fleet, and `skein ci wait` waits for hosted CI runs without using up GitHub's hourly calls.

Install `skein` and `skein-engine` together, then run `skein engine restart` right away. The old Engine ends by itself soon after its program is replaced. Where start at login is off nothing starts the new one, and every tool call of your agents is refused until you do. Agents that run stay up.

An agent's command line that skein can't read is refused, and the refusal says what to write instead. Where a card tells an agent to run a long script on one line, put the script in a file and name the file.

Coming from 0.5 or older, read "Before you update" in [v0.6.0's notes](https://github.com/birdtable/skein/blob/v0.6.6/.changes/v0.6.0.md) first: commands have new names, a command acts when you type it, and you need a backup made with the version you have.

- Added: while GitHub refuses skein because the login's hourly calls are used up, `skein agent` says how many run-log lines wait on this machine beside the time they are written after. The app says the same on a fleet's screen while a line waits.
- Fixed: on a computer whose processor is full, `skein agent` could take 7 to 27 s. Where the Engine has a reading of the fleet, the answer now takes about 3 s at most, and says how old the reading is and what could not be read in time. One agent's slow transcript no longer leaves every agent's context unread. `skein agent --debug` says how long each step took.
- Changed: when an agent asks `gh api` for the same thing again, skein asks GitHub only whether it has changed. A read that has not changed no longer uses up the hourly calls that every agent of the login shares.
- Added: `skein ci wait <owner/repo> <run-id>…` waits for hosted CI runs and says how each ended. It is for agents, in place of `gh run watch`, which skein refuses: it asks GitHub every 3 minutes, once for all the runs, and a list that has not changed uses up none of the hourly calls that every agent of the login shares.
- Fixed: `skein fleet start` no longer says that an agent skein has just started runs outside skein's launcher. It asks the launcher once more before it says so.
- Fixed: a note sent to an agent in the first seconds of its session could wait until the end of its turn, 20 minutes in one case, while the sender was told that its hook had not delivered it. It now arrives as soon as the session has started.
- The push check holds a line that runs a variable's text where it can't read that text.
- skein now builds with go-shell v0.8.2. A command line its reader can't read, a shell with an option it doesn't know among them, is not run, and the refusal says to the end what to write instead: for a long text, a file.
- The heavy-job check reads a shell's options as go-shell does.
- Fixed: a clean stop no longer holds up its fleet while the agent's old scratch is deleted. With thousands of old clones in it that took minutes, and no other agent started or stopped until it was done. It now runs beside the rounds, `skein agent` says so while it runs, and an agent you start again meanwhile keeps its files.
- Fixed: a start, stop or pause that hung in the Engine no longer keeps the fleet's next commands from being taken. It ends after 14 minutes where it may start an agent, 5 where not (plus its own `--wait`), and the answer says what it did and that nothing more of it is applied.
- `skein job` runs nothing where it can't read the script a shell is given, as in `skein job lint -- bash -c '…'`, and says what to write instead.
## v0.6.5 (24 December 2026)

The app and the typed commands have a new design, from the Fleets screen to a fleet's stop: what needs you comes first, and a fleet is one list. A restart of the Engine no longer waits out the login service's pause, and an Engine you stopped stays stopped.

**Before you update,** look at your agents' cards. The dispatch and pickup skills name no outside tool any more, so a card must say where the team's tickets live and which commands find, open and read one. One line in the fleet's shared file is enough. Without it an agent has to ask its lead.

An agent that sends keystrokes or clicks brings the app they are for to the front earlier in the same line, or the GUI guard holds the line. Say so on its card.

Install `skein` and `skein-engine` together, then run `skein engine restart` right away. The old Engine ends by itself soon after its program is replaced. Where start at login is off nothing starts the new one, and every tool call of your agents is refused until you do. Agents that run stay up.

A script that reads skein's text needs a look: what a start, a stop, a pause and `skein fleet show` print is new, and a command's first line no longer says `counts unread`; where nothing was counted it is the fleet's name. `skein agent --plain` prints the same columns. `--json` keeps every field and adds a few, and some reasons inside it have new words. Go by the fields and the exit code, not by the words.

Coming from 0.5 or older, read "Before you update" in [v0.6.0's notes](https://github.com/birdtable/skein/blob/v0.6.5/.changes/v0.6.0.md) first: commands have new names, a command acts when you type it, and you need a backup made with the version you have.

- The dispatch and pickup skills name no outside tool: where a team's tickets live, and the commands that find, open and read one, are on its own cards.
- Fixed: `skein fleet show`, `skein agent` and the app say an agent works as soon as its turn begins. They could say it was idle for up to 15 seconds more.
- A hook's program or interpreter is now said to be missing in three more cases: on Windows when the PATH holds only its `.cmd` or `.bat`, which git's own shell does not find, or a file with no ending that does not start with `#!` (a script with no ending, as npm installs, counts as found); when it is found only through a relative `PATH` entry; and on macOS and Linux when your user may not run the file.
- Fixed: `skein job --shell` no longer promises the aliases of your shell's startup files, which never applied. Their functions do apply, so write an alias a job needs as a function.
- Fixed: where the Engine ends as it starts, the command that started it says why, in the Engine's own line, and which log holds it. It named a log that did not hold the reason.
- Fixed: on Linux, for an account with no systemd user session, as in a container, `skein fleet init` and `skein engine start` start the Engine and say that start at login is off and why. They were refused. Where skein can't tell whether there is a session, as after `su`, it starts nothing and says what to do.
- Added: `skein fleet show`, `check`, `start`, `stop`, `report`, `history` and `usage` take the fleet's name after them, as `--fleet` does. Two names that differ are refused.
- Changed: a start that waits for room says which limit is full and its count in a sentence, and a start of an agent already idle says for how long.
- Changed: a refused stop says on one line what is unsaved and that nothing was touched, and offers `push and stand down` as the message to send.
- Changed: a command that needs an agent's name and got none says so without `error:` in front.
- Added: a fleet with nothing running shows how many agents it has and the command that starts them.
- Changed: `skein fleet start` says each agent's start as it lands, then how many started, queued and failed, and no longer prints the plan first; `skein fleet start -n` still does.
- Changed: `skein help` opens with what each verb is under its noun, what holds for every command, and what each exit code means. It no longer lists each name 0.6 retired: typing one names the new one, and `skein fleet check` finds them in a roster.
- Changed: the app's top line shows Fleets, this folder's fleet, the one you have open and each fleet that needs you, with a bare count, and the rest as `+2`. `→` still goes through every fleet. A fleet's own screen is titled Overview.
- Changed: the app's bottom line shows the keys of the screen you're on and leaves out `?` for help and `m` for this computer, which still work. On Fleets it names `skein fleet`.
- Fixed: the Engine sends an agent's configuration to its record when it changed, or once an hour, and no longer each round. With 26 agents of 1,200 deny rules each a round now allocates 21 MB, where it was 149 MB.
- Fixed: a command an agent runs is read once for all of the agent's deny rules, not once for each rule.
- Fixed: a transcript nothing was written to is no longer read again each round.
- Changed: the app's Fleets screen has `This computer …`, with the Engine, the account in use and the free disk, and `Every command …`, which lists what skein does when it is typed. What needs you gives the reason first and how long it has waited last, and a fleet's row leaves out what waits and what is off, which its own screen says.
- Changed: with no fleet yet, Fleets says what a fleet is and offers `New fleet …` and `Add a fleet …`. Once there is one, `Add a fleet` is no longer listed.
- Changed: New fleet in the app asks where the fleet lives, who is on it and what it will write, one screen each. It shows the folder's git repo, branch and changes, and the Claude, tmux and Superset this computer has. What it couldn't read, it says so. The name can be typed over the folder's.
- Added: New fleet can copy another fleet's setup, its `skein.toml` and kinds, with new names for its agents and this folder's repo. The other fleet's home, phase, run log and notices are left out, and the plan says which. A copied `trust_folders = false` stays, and the plan says Claude will ask you to trust each folder.
- Added: once New fleet has set a fleet up, the app offers to commit `skein.toml`, a copied setup's `kinds/` files and the run log it made, on your key alone. It takes only those files, runs your hooks and your signing, and pushes nothing. Where something else is staged, or you're on another branch or in a merge, it says why not and shows the lines to type. The new fleet's own page then opens, saying it is ready.
- Changed: a new fleet's first builder is called `builder-1`, not `builder`, so the next is `builder-2`. A fleet you already have keeps its names.
- Changed: `skein fleet init` takes the folder's origin as the repo its agents work in. It writes `me/<name>`, as before, where the folder has none.
- Changed: a queued agent held by the cap, its team's share, its kind's max, the computer's cap or memory is no longer counted as needing you: it starts by itself as room frees. One held by a full disk or a failed setup step still is. The app, `skein agent`, `skein fleet show` and the morning report count alike.
- The GUI guard holds a shell line that sends keystrokes or clicks, however free the screen is, unless the line activates the app they are for before the first of them. An `activate` after the click, for another app or only printed does not count, and the guard no longer asks which app is in front. It reads what `xargs`, `find -exec` and `caffeinate` run, a shell fed by a pipe and a script piped into `osascript`. It still holds screen calls while the screen is locked or a person is at it. A line that only names cliclick or osascript, as `which cliclick` or an install does, goes through: only a line that runs one is held.
- Changed: with the Engine down, the app says when it stopped and how many agents are still open, then the one row that starts it. Once it is back it says how long it was down.
- Changed: the app's tabs hold every fleet with an agent running, beside this folder's.
- A round reads at most 8 down agents' folders anew, and one that git could not read is not read again for 5 minutes, instead of every folder every round. With many agents down, an on-demand one that went down with unsaved work may be restarted some rounds later. A stop, a stand-down and a remove still read the folder as they act.
- Changed: in the app, a fleet with nothing running says so in a sentence, and this folder's fleet says who a start brings up now, who follows once a lead is ready and how many wait for work. `Settings …` lists its warnings in full and `Run log …` shows today's; the overview only counts the warnings.
- Changed: the app's Engine page says in one line each which fleets it keeps, what waits for it and when it was last down. "Fleets" and "Busy with" open pages of their own.
- Changed: stopping the Engine with agents open first offers to keep it running, and names the command that pauses them.
- Changed: This computer opens on whether it is ready for skein, by Claude Code's version and your fleets. Accounts, Job slots, Data and Permissions each say more in one line, and Disk says how much scratch the agents hold.
- Changed: in the app, a fleet at work is one list: who needs you first, with why, then each agent that runs, which Enter opens, and one row for those that don't run. What happened since you last looked is one line, and the run log's screen gives each failure and its reason.
- Changed: where skein stopped starting a fleet's queued agents, its overview says when, and opens the Engine's page, which says why.
- Changed: in the app, a fleet's start has a line for the Engine where it brings that up, and one for each agent: resuming its conversation or starting, with the seconds, waiting for its lead, or up. It says that you can quit while it runs.
- An agent's screen in the app is the agreed page's: its stop says "stands it down, clean, pushed", a session in Superset is named by its tab, and it has no line counting the fleet's agents.
- Going into a session under Superset names the workspace and tab it is brought to.
- Inside a tmux client, the key named to come back is one the tmux in use binds, and it is said again in the status line after the switch.
- `skein doctor` names a folder that an access list on macOS or Windows lets another account write, and says that chmod does not change it.
- Fixed on Windows: where Claude's sessions folder is a file, or lies below one, skein says the sessions could not be read. It said there were none, so a running agent could read as stopped.
- Changed: in the app, a fleet's start that ended says who started, who resumed a conversation and who still waits for a lead, with a row to talk to the first of them. An agent that didn't start is named with why, and has rows to try it again and to read its log.
- Fixed: in the app, a fleet's tree of agents and the counts over it are of one reading. After a change they could disagree for up to 8 seconds. The tree also opens at once.
- Added: in the app, a fleet's overview has a Stop row. It says how many agents stand down and whether any has unsaved work. While the fleet stops, each agent has a line, and the end says that everything was saved, or which agent keeps running and why, with leaving it running selected first.
- Deny, gate and heavy-job rules read a program by its command name.
- Changed: in the app, a fleet's Settings say whether its files are sound and list a row a warning. A warning opens on its own, with the line as it is written, what is wrong with it and, for a deny rule that reads the whole command line, what to write instead. The file opens at that line in the editor that VISUAL or EDITOR names.
- The push check reads more forms of a line.
- Fixed on Windows: where a folder skein lists is a file, or lies below one, skein says it could not be read. It took it for an empty one, for a home's skills and subagents, the transcripts, cswap's profiles, the agents' folders and the run log lines that wait.
- Fixed: in the app, a fleet's stop that waits long for a busy agent no longer reads as one that did not finish.
- The Engine's own prune no longer walks a running agent's folder, and it walks a folder
  once, not twice; the size it says of one it deletes is about, from that walk. When `round_limit` stops it, it stops there, deletes what it had judged by
  then, keeps what it walked, and goes on from it ten minutes later; before, the walk ran on past the limit, and a prune with long
  folders of running agents could start again after every round. A folder whose walk alone takes the whole limit
  is left out for a week, and the prune's line names it and says until when. In the first 30 minutes after a start, a prune runs only when the
  disk needs it.
- skein now builds with go-console v0.26.1.
- `TMPDIR`, `TMP` and `TEMP` in a job's `env` table in machine.toml are ignored now, in small letters too, and so are `skein_cores` and `skein_job`: each run keeps the temp folder, the cores and the slot that `skein job` gives it. `skein doctor` and `skein fleet check` name such a line. Before, `TMPDIR` there was an error in the file.
- A note that an agent is near its context limit is delivered first, before the other notes waiting with it.
- An agent's deny list is shorter: a deny on another program, as `Bash(*python3 *)`, no longer gains an entry for each command of skein's that 0.6 renamed. A rule that says an old command, flag or variable of skein's still holds the new one, and more lines keep their rule under the new names. An agent whose list changes is shown as changed since its start.
- A person's `skein engine start`, `skein engine restart` or `skein fleet start` no longer leaves the Engine down for the login service's pause of up to a minute: its unit is stopped and then started, on every system alike. The pause still counts where the unit doesn't start at login or was loaded from another file.
- An Engine that `skein engine restart` stopped and that did not come up again, also where the restart was cut half way, now says that a restart stopped it, not that a person did. A restart whose old Engine is still ending no longer says that the login service starts the new one by itself.
- Fixed: skein reads a gh call that writes as a write also where a flag has its value glued on (-XDELETE, -fbody=x) or -R stands before the verb (gh pr -R owner/repo merge). Its count of an agent's writes holds them, and no --cache is put on them.
- Changed: in the app, Start one agent says since when each agent is off and when one went down. A start with no room says which limit is full and offers to pause an idle agent. The start itself says whether it goes on with the last conversation, who follows it, and offers the agent's session, its team and a stop.
- Fixed: an Engine that a person stopped could be started again by its login service where its end failed, or ran past the 40 s limit and was cut. Such an end now counts as a clean one, so it stays stopped, and `skein engine stop` says what it failed on or ended without. An Engine that crashes is still started again.
- Changed: standing a fleet down keeps when and why an agent was off already, and `skein` says who stood down the agents it ended. A start of the fleet starts the same agents as before.
- `skein engine restart`, `start` and `stop` say one count for each fleet, such as `acme: 24 agents resumed`, in place of every agent's name, which a restart printed twice. Only an agent that did not come back is named, and one that can't be read is counted as unread. `--json` still names every agent.
- The fast-forward of the roster's clone no longer overwrites an ignored file that the new commits track: it is refused, naming the file.
- Fixed: when an agent isn't stopped because of unsaved work, the app says what is unsaved; it showed a command to type in its place.
- skein reads its own command lines the way the command itself does.
- Changed: a start of an agent that already works says for how long, a start that waits at the fleet's share says how many run and which idle agents to pause, and a fleet start counts its fleet once and, where its agents only wait, ends on no reason line. `skein agent start --dry-run --json` gives a waiting start's reason in the same words as the text.
- Changed: where a start finds no room, the idle agents offered for a pause are listed with the one idle the shortest first, in the app and in a typed start.
- A lead is told of its reports' red runs under load in one note: how many, their span and the latest one.
- skein now builds with go-proc v0.54.1. On macOS a kill of a process group goes on until no live process it can reach is left. The docs of its service package say when Restart waits.
- Fixed: a command could be refused with "the Engine runs no loop for that fleet" just as the Engine started that fleet's loop again, where the loop before it had stopped asking over a minute earlier. The command now waits for the loop that starts.
- Changed: a tool call refused because skein's Engine is down opens with `skein-hook: refused (engine_down).`, so an agent sees at once that skein refused it and why.
- Changed: a stop refused over unsaved work says `2 commits aren't pushed, and 1 file is changed`, in the same words wherever skein says it.
- Fixed: at a terminal, a long line of a start's or a stop's answer goes on under its own column, and no longer shows a `\n` where it breaks.
- skein builds with go-gitrun v0.11.0.
- On Windows, whether git brings the program a repo's hook names is read from git's own folders, where a list of four names
  stood in. When git's folders can't be read and the PATH doesn't hold the program, the start says so and calls it unread.
- On Windows, skein's own git takes the home a person's git takes: HOME where it is set, else the account's folder. Before, it
  always read the account's folder, so a HOME elsewhere gave it another configuration and another login.
- Fixed: a fleet's start gives each agent one line. An agent whose repo's push hooks could not be armed was said not to have started, and on the next line that it had.
- Fixed: a start no longer tries to arm the push hooks of a clone that is not there and that it does not make.
- Fixed: `skein fleet show` and the app list the notes held for the agents of a fleet at rest, with who each is for, who sent it and how long it has waited, and `skein fleet show` says there that the Engine's reading is old.
- Changed: a command's first line no longer says `counts unread`: where nothing was counted it is the fleet's name, with why where the Engine is not started, down or another version. A command that names an agent the fleet does not have, or whose fleet's files do not load, says the error alone.
- Fixed: after a start the Engine reads a transcript's history back from its database only where the transcript has grown. It read back every transcript's before.
- Changed: a fleet's start says under an agent's line what failed beside its start, as telling its lead or keeping its session id, and names an agent it could not pause to make room.
- Changed: the help, `skein fleet history --check` and `skein data restore` say the fleet's history, not its ledger, and a stop says an agent stays stopped until `skein fleet start`, where it told of a part of skein no command names.
- Changed: `skein agent` says once why an agent waits for you, where a permission prompt was named twice on its row.
- Changed: the README shows the app, its Fleets screen and a fleet's overview, for a dark and a light page, and `skein agent` over a fleet at work.
## v0.6.4 (23 December 2026)

`skein engine restart` no longer gives up on an old Engine that is slow to end, a big fleet's rounds leave the machine time between them, and `skein engine profile` shows what a busy Engine is doing.

Install `skein` and `skein-engine` together, then run `skein engine restart`. If that first restart says the old Engine is still ending, that one is the older version, without the new limit: run `skein engine` until it no longer shows, then `skein engine start` if the new one has not started by itself.

Coming from 0.5 or older, read "Before you update" in [v0.6.0's notes](https://github.com/birdtable/skein/blob/v0.6.4/.changes/v0.6.0.md) first: commands have new names, a command acts when you type it, and you need a backup made with the version you have.

- Under WSL, `skein doctor` asks the system what holds the state folder and each clone, and no longer goes by a path under `/mnt`. It finds a Windows drive mounted anywhere, and a network share, and it leaves a Linux disk mounted under `/mnt` alone. Under WSL 1, where the system's answer can't be placed, it says that it could not tell.
- `skein doctor` under WSL asks whether systemd runs instead of reading `/etc/wsl.conf`, so it no longer calls systemd on before you have restarted WSL. It also says when systemd runs but not for your account, and what to do then.
- Fixed: when the Engine took a fleet over, it sent a "red run under load" note for every such run of the last two hours. Each agent and its lead now get one note with the count, the time span and the latest run, and only for runs of the last 15 minutes that ended after the fleet's loop began.
- An agent you rename with `skein agent rename` starts with the NOW line it left off at. Its brief said there was none, since the line stands in the run log under the old name. An agent renamed before this version gets it from its next rename on.
- A command sent right after the Engine starts is held until the fleet's loop first asks for one. It was refused with "the Engine runs no loop for that fleet" while the loop was starting. A loop that still has not asked 75 seconds after the Engine took its fleet is refused as never having asked.
- Fixed: a job that failed while the machine was loaded was called "load-suspect", and its agent told to rerun it alone, whatever had failed, a plain compile error included. That is now said only of a run that timed out or was killed (exit 124 or 137).
- `skein fleet check` warns of a `[lanes]` entry that names an agent the roster lacks, names one twice or joins fewer than two agents. Such a lane loaded with no word and joined nobody.
- `skein doctor` warns of an agent whose scratch and tmp hold more than `scratch_warn_bytes` or `scratch_warn_files` under `[guards]` in machine.toml, 2 GiB or 200,000 files and folders unless set. The two keys were read and did nothing. `skein fleet check` warns of a limit below 1.
- An agent at its prompt while its own `skein job` holds or waits for a slot is not idle: `idle_timeout` no longer stands it down, and no waiting start pauses it. Its idle time counts from when its last job let its slot go.
- A lead can take back any note an agent sent to one under it: `skein agent send NAME --withdraw ID` was its sender's or a person's alone. `--withdraw all` takes back every one you may, and neither wakes the agent. A note a person sent stays a person's to take back.
- A pause the Engine refuses says why in your terminal, as an agent back at work or a fleet's turn held too long; it could say only "it ended refused".
- A commit or pull request line refused as unreadable for a here-document inside a substitution now says to use `git commit -F -` or `gh pr create --body-file -`.
- `skein doctor` says how many GitHub calls the machine's agents made in the last hour: REST, GraphQL, and how many of them made something (a comment, an issue, a pull request), which GitHub limits apart.
- What agents make on GitHub (comments, issues, pull requests, reviews) is spaced a second apart across every fleet on the machine and stops at 500 an hour, GitHub's own figures for one login, with a line that says when the next one goes through.
- An agent's comment, review, issue or pull request that GitHub refuses for its limit is sent again once, a minute later, in the same `gh` call. Refused again, the call fails and says when to send it after.
- The Engine reads a long history of events with less work: the rows of an earlier page are left out as the table is scanned, and a row's data is no longer encoded a second time to learn its size.
- A big fleet's rounds no longer run back to back. After a round that took long the Engine waits
  twice as long as it took, thirty seconds at the most, and the turns that ended meanwhile are read
  in one round. A command, a message kept for an agent and the end of a stand-down don't wait for
  it. A round that is quick is followed after five seconds, as before. `skein engine` says how long
  each fleet's loop waits (`round_gap_s` in `--json`).
- `skein engine profile` has the running Engine write what it spends its CPU on over 30 seconds, and what it allocates, to files in skein's state folder, with no restart. It prints the folder and the commands that read the files. An agent may ask too, and a second ask while one is written is refused with the reason. The files hold function names, sizes, counts and times, and no rule, prompt, message, config text or credential.
- An Engine told to end is gone within 40 seconds. Something it waited for could hold it for minutes, and `skein engine restart` then gave up while the old Engine was still ending. Past the limit it says in its log what it still waited for, and ends. A restart that finds the old Engine still ending now says so, and which command shows it.
## v0.6.3 (23 December 2026)

skein finds its fleet from any folder inside it, `--json` works on every command, and a mistake in any config file is told one way: the file, the line, the key and what was expected.

Install `skein` and `skein-engine` together, then run `skein engine restart`.

Coming from 0.5 or older, read "Before you update" in [v0.6.0's notes](https://github.com/birdtable/skein/blob/v0.6.3/.changes/v0.6.0.md) first: commands have new names, a command acts when you type it, and you need a backup made with the version you have.

- A value of the wrong kind in machine.toml is told in the words skein.toml's is, "cap is a string here, an integer was expected", and every one in the file is told at once.
- A number too big for skein to hold, under a machine.toml key skein does not know, is refused; it was only warned of.
- The app says on every screen how many agents run, need you, are queued, off or down: a fleet's own screens for that fleet, and Fleets, Find and This computer for all of them together. The agents listed as running say there is nothing for you to do.
- **`--json` is a flag of every command, and works before the command too.** `skein --json version` is `skein version --json`, and `skein --help` lists it once with the other flags every command takes. A command with no answer to give refuses it, exit 2, and says why: `skein log` and `skein help` among them.
- **`skein fleet init` no longer ends in an error where `skein-engine` is missing**, as after `go install`, which gives `skein` alone. It writes `skein.toml`, says where `skein-engine` goes, and exits 0; the next `skein fleet start` registers the fleet.
- After `skein engine stop --pause-first`, or the app's row that stops the Engine and its agents, one start of the fleet brings back the agents that stop paused, in the app and with `skein fleet start`. An agent paused for any other reason stays paused.
- **skein finds its fleet from a subfolder.** In `acme/kinds`, a command, and `skein` on its own, takes `acme`'s `skein.toml` from the folder above, as git does, and the command says which file it took. `--file`, `--fleet` and `SKEIN_FLEET` still win, and the look upward stops at your home folder.
- A machine.toml with a [runtimes.claude] table, as a later skein reads, is no longer refused: skein fleet check and skein doctor warn that they do not know it, and the rest of the file is in force.
- The app says why a fleet's agents don't start by themselves: skein stopped trying after its loop failed, which it now says with nothing queued too, and while a start is still under way. An agent queued behind a lead you paused or stopped names that lead, and one paused to make room says for whom.
- Start on an agent's own screen starts that agent, without asking for it again. A result line goes once it is out of date, the Engine's Stop row says it pauses the agents that run first, and nothing is said twice.
- The app adds a fleet a folder has already: Fleets ends on "Add a fleet …", which asks for the folder, says what it does, and puts the fleet on skein's list without changing its skein.toml. A name another fleet here has is refused first.
- New fleet's third step names skein's plugin and Claude's trust for the agents' folders, with the command that writes each.
- **The `git merge` line for a roster clone that is behind keeps your ignored files.** skein prints it with `--no-overwrite-ignore` now, so where a new commit would write over a file git ignores, git refuses and names the file.
- **`skein fleet start --help` names `engine enable`.** It printed `{engineenable}` where the command's name belongs.
- On macOS, if you upgrade and then put an older skein back while the Engine is still running, the Engine starts nothing for some runs until it restarts. Run `skein engine restart` after going back.
- On macOS, when the Engine's login item has been switched off with `launchctl disable`, setup
  now says so and names the command that switches it back on, and carries on.
- A key skein does not know and a value of the wrong kind are told one way in every config file: the file, the line, the key, what was expected, and the known key nearest a misspelt one. A key set twice and an agent's name skein can't use say what was expected too.
- Every value machine.toml's checks refuse is told with its line, as skein.toml's are, so an invalid `keep_days` is found at once.
- The Engine is handed the folder variables your system reads: `LOCALAPPDATA` and `USERPROFILE` on Windows, where it was handed `HOME` and XDG names that move nothing there. An XDG variable that moves none of skein's folders, such as `XDG_SESSION_ID`, is no longer handed on.
- `skein engine restart` and `skein engine start` no longer give up after 30 seconds while the
  login service still pauses before it starts the Engine: they wait that pause out and 30 seconds
  more, say after a few seconds what they wait for and until when, and past it say that the
  Engine may still come up, not that it is down.
- A `skein job` run's temp folder is `skj-<random>` in your account's own temp folder for skein, `<temp>/skein-<uid>`, and under `/tmp` only where yours is too long for a socket. It was right in `/tmp`, which every account shares. Where that folder is refused, as on a disk mounted `nosuid`, the run uses the temp folder it was given and says why.
- The fix for a config file another account can write says "(as an administrator)" on every system; on macOS and Linux it said "(as root)".
- With an agent down since before the machine last restarted, `skein agent send` and each round of
  the Engine no longer read every event the fleet has had since then. They look for the end of its
  last session alone, and once that is known, or known to be missing, they do not look again, after
  the Engine restarts too.
- skein reads commands with go-shell v0.5.1.
- Fixed: an agent that skein's Engine starts in Orca gets its fleet's PATH and folders, and `orca` is looked up on that PATH. Both came from the Engine's own environment.
## v0.6.2 (23 December 2026)

Mends for v0.6.1. With long lists of deny rules v0.6.1 is slow, and an agent whose settings are very long does not start with it. If that is your fleet, this is the version to have.

Install `skein` and `skein-engine` together, then run `skein engine restart`. From this version on that also works while the Engine of another release still runs.

Coming from 0.5 or older, read "Before you update" in [v0.6.0's notes](https://github.com/birdtable/skein/blob/v0.6.2/.changes/v0.6.0.md) first: commands have new names, a command acts when you type it, and you need a backup made with the version you have.

- Fixed: on Windows, each agent's session held three idle shells that nothing used. New sessions start with psmux's spare shells off.
- In the app, ↵ on an agent that `/` finds opens that agent's own screen, whatever it is doing, and the bottom line names the command that shows it. ↵ on a row under Needs you on Fleets opens the agent's screen too. Where the app does not find the agent in its fleet's roster, ↵ opens the fleet with that same row selected.
- Fixed: `skein engine stop --pause-first` could exit 1 after 10 seconds, saying a process still held the Engine's lock, though the Engine was ending: it did not wait for a fleet it had just let go whose loop was slow to end. It now says whose loop it waits for, and waits.
- Fixed: on a loaded computer an agent could start with no brief and get none of its notes until its turn ended. The hook that gives both was cut off at 10 seconds, of which one git read could take 8. It now has 20.
- Added: when an agent works and none of the notes sent to it get through, its lead is told within about a minute, once, with what to do. `skein agent` says it too.
- Fixed: after an upgrade, `skein engine restart` and `skein engine stop` work on an Engine of another release that still runs. They were refused with `door mismatch`, in the words that named `skein engine restart` as the way out, so the only way on was to end the process by hand. A restart ends the old Engine, starts the new one, touches no agent and says both releases. `skein engine stop` over another release's Engine is refused while an agent runs, and with `--pause-first` or `--with-agents`, and says to restart first.
- Fixed: an agent the Engine started could not find Superset, so its note to a sleeping agent was posted and the wake failed. Such an agent now starts with its fleet's PATH. Agents that already run can wake others with this version, with no restart.
- Fixed: `skein` on its own draws its screen at once and prints nothing before it. It used to print a banner and wait until every fleet and its settings warnings were read, so a slow Engine left an old-looking, empty terminal.
- Fixed: the app says that it's reading your fleets, and after 5 seconds that it's slow and what to do. A list that can't be read now says to run `skein doctor`.
- Fixed: a fleet with many deny rules made skein slow and kept the Engine at several cores. skein worked out what each rule denies under the 0.6 names for every agent, and again at every tool call it guards. It now does so once for each rule, and what each rule denies is the same.
- Fixed: `skein fleet check` no longer says that a deny rule without `skein` in it, such as `Bash(*; prune *)`, "names what 0.6 renamed".
- Fixed: an agent with a long deny list, more than about 64 KB of settings, could not be started: `skein agent start` failed with `recording its config: ... http: request body too large`. A config may now be 8 MB, and one past that is refused with its size, the limit and what to shorten. A fleet's configs together could pass 1 MB, which stopped the Engine from keeping any of them; they may be 8 MB too.
## v0.6.1 (23 December 2026)

This is the first 0.6 to download, and it holds all of v0.6.0. v0.6.0 has a tag and was never published, since its release run was red on macOS. What it changed is new here too: [its own notes](https://github.com/birdtable/skein/blob/v0.6.0/.changes/v0.6.0.md) say it line by line, and the list below is what came after it.

Coming from 0.5 or older, read "Before you update" in v0.6.0's notes first: commands have new names, a command acts when you type it, and you need a backup made with the version you have.

skein and skein-engine speak door 50, as v0.6.0 does: install both together. While a 0.5 Engine runs, stop it with the skein you have, before you replace anything: `skein engine stop --apply`, then put `skein` and `skein-engine` in place, both, then `skein engine start`. Your agents stay open, and their tool calls are refused in between. Corrected on 23 December 2026: this said to restart the Engine after the swap, which fails here on an older Engine. v0.6.2 mends it.

- Changed: in a session skein started, a Bash or Monitor command that skein can't read is refused before it runs, and the refusal says how to write it: every quote and bracket closed, each here-document with a command and a line of its own and no quote after it, lines ended with LF alone, and no control escape in `$'...'`.
- `skein agent start` says what came of the agent when the Engine got to it first: that it is already running, or that it is queued and why. Before, it could end with "the Engine applied it" alone.
- Fixed: on a Mac, after `skein engine enable`, a command that started the Engine said that start at login was off. It is on, and the line now says so: macOS takes it up at the next login.
- Fixed: `skein fleet start --dry-run` and `skein agent start NAME --dry-run` work while the Engine is stopped. They say they would start it, and that each agent's start is checked once it answers. They failed with `nothing can be planned`.
- skein agent remove keeps the comments that are not the agent's own: one with a blank line between it and the agent's line, or its team's table, is the block's before it and stays. It was deleted with the agent.
## v0.6.0 (23 December 2026)

v0.6.0 was not released: it has a tag and no files, since its release run was red on macOS. Everything below comes with v0.6.1, the first 0.6 to download.

skein is now an app in your terminal: type `skein` to see every fleet, what needs you, and to start, stop and talk to your agents.

Commands are named by what they act on, such as `skein fleet start` and `skein agent pause`, and they act when you type them. The old names are refused, so read "Before you update" first.

Windows is still a preview, and WSL is the tested way there. Tested with Claude Code 2.1.355.

- **Before you update.** 0.6 renames skein's commands and a command now acts when you type it. Read this part first.

  - **Make a backup, with the version you have:** `skein backup --to <folder> --apply` (from 0.6 on, `skein data backup`). 0.6 raises the version of each fleet's database, and an older skein-engine does not start on it. Without the backup you can't go back.
  - **Install skein and skein-engine together. While a 0.5 Engine runs, stop it with the skein you have, before you replace anything: `skein engine stop --apply`, then put `skein` and `skein-engine` in place, both, then `skein engine start`. Your agents stay open, and their tool calls are refused in between.** They speak door 50, and two different releases refuse each other. Corrected on 23 December 2026: this said to run `skein engine restart` after the swap, which 0.6.0 and 0.6.1 can't do to an older Engine. From v0.6.2 on they can.
  - **Old command names are refused.** `skein up` is now `skein fleet start`, `skein status` is `skein agent`, `skein send` is `skein agent send` and `skein park` is `skein agent pause`. The app opens with bare `skein`. `--project` is `--fleet`. An old name runs nothing, exit 2, and names the new one. Change your cards, skills, scripts and cron lines: `skein fleet check` lists what a fleet's own files still type.
  - **`skein down` became `skein fleet stop`, which stands every agent down.** `down` stopped none. Look for it in scripts before one runs.
  - **A command acts without `--apply`.** To see what it would do, type `--dry-run` (`-n`). A line you kept as a preview because it lacked `--apply` now acts. In an agent's session a command still needs one of the two, until v0.7.
  - **A script that runs `skein prune`, `data restore`, `agent remove`, `fleet remove` or `engine stop --with-agents` with no terminal needs `--yes`**, and exits 2 without it.
  - **A `SKEIN_PROJECT` you set yourself is refused.** Use `SKEIN_FLEET`. Sessions that skein started still carry both.
  - **An allow rule on an old command name allows nothing now.** Rewrite it, or the agent is asked. A deny rule keeps holding.
  - **`skein fleet start` no longer sets the Engine to start at login.** On a new Mac or Linux machine run `skein engine enable` if you want that.
  - **If your fleet proves trees with train lines in its run logs**, name its `tiers` under `[runs]`, or `land_requires` refuses the push (below).
  - **If a command of yours starts a `skein job` of its own**, such as a push gate, name it under that job's `own` in machine.toml (below).
  - **Scripts that read `--json` or exit codes:** a dry run of `fleet start` now exits 0 where it exited 1, and `fleet start` and `agent diff` put the plan and the changes under `plan` and `diff`. `skein engine --json` no longer gives a fleet's `kept` and `since`.
  - The old `worker_*` keys in machine.toml, and `project =` in skein.toml, only warn. Delete the first and rename the second to `fleet =` when you like.
- **Commands go noun first.** `skein fleet`, `skein team`, `skein agent`, `skein kind`, `skein engine` and `skein data` each hold their own verbs, and docs/commands.md has the whole list. An old name ends 2 with `reason: renamed` and the name to type. `skein fleet check` finds old names in what a fleet's agents read (its config, cards, skills, and allow and deny rules), one finding a line with today's name, and ends 1 for any. `skein fleet stop` takes the fleet off the Engine and stands every agent down. A session skein starts carries `SKEIN_FLEET` and, for this release, `SKEIN_PROJECT`. `skein fleet init --name` and `--agents` were `skein init --project` and `--team`.
- **What skein prints, its help, its docs and the skills it installs use one word for each thing.** A fleet is a fleet, no longer a project, and skein.toml is its roster file. The Engine runs a loop for each fleet, no longer a worker. An agent is paused (not parked), a session is imported (not adopted), and an agent that stood down idle is off (not asleep) until a note or `skein agent start` wakes it. A script that matches the old lines needs the new ones: `skein-engine` now says `acme's loop starts`, and `skein agent` says `loop 14 rounds in 10m0s`. The keys and values of `--json` and the ledger's actions have not changed.
- **A command does what it says when you type it.** `--apply` is no longer needed. `--dry-run` (`-n`) says what a command would do, changes nothing and ends 0 whatever its plan holds. No command asks "Apply?" any more. Five ask before they act, since what they take away does not come back by itself: `data restore`, `prune`, `agent remove`, `fleet remove` and `engine stop --with-agents`. `-y` or `--yes` answers in advance, and with no terminal and no `--yes` they exit 2 with `reason: needs_yes`. In an agent's session a command that acts needs `--apply` or `--dry-run` until v0.7, and one with neither runs nothing, so a deny rule on `--apply` still holds. `skein job stop --dry-run` from an agent's session only lists the runs.
- Every command takes the same flags: `--fleet` (and `SKEIN_FLEET`) names a registered fleet, `-n` or `--dry-run` changes nothing, `-y` or `--yes` answers a question in advance, `-q` or `--quiet` leaves out the lines on the way, `--plain` prints at a terminal what a pipe gets, `--no-color`, `--no-input` asks nothing, `--debug` says on stderr where the time went, and `--version` prints the build and runs nothing. `skein --dry-run` opens an app that shows each command and runs none.
- **A deny rule on a renamed command keeps holding.** `Bash(skein stop*)` now also denies `skein agent stop` and `skein fleet stop`, the two commands it became, and so does every deny rule on a name 0.6 retires, with a flag, an agent's name, the program's full path or a `*` anywhere in it too. The rule you wrote stays as it is.
- `skein fleet check` and `skein fleet start -n` name each of those rules, with its file and line and what to write in its place, or beside it where the rule holds more than that. Once the new rules are written, neither names them again.
- `Bash(skein up*)`, on what is now `skein fleet start`, also denies `skein fleet start -n`, the dry run that was `skein plan`.
- An allow rule gains nothing from the rename. `skein fleet check` names it, and the new command stays unallowed until you change the rule.
- An agent with such a deny rule gets a new config hash, so `skein fleet start` restarts it once.
- **Every command takes `--json`** and answers with one object for its run: each change it made or would make, the error, the reason and retry, and the word and code it ends on. A command that acts on agents (`start`, `run`, `stop`, `pause`, `send`, `diff`) lists each agent with what came of it, such as `started`, `queued`, `not_stopped` or, on a dry run, `planned`. The lines a person reads go to stderr, the exit code is unchanged, and nothing is asked at a terminal.
- Every skein command that fails now ends on one more line, last, on stderr: `reason: <token> · retry: safe|no|after N s`, in the form a refused tool call already has. A script can branch on the token, such as `start_failed`, `unsaved_work`, `not_idle` or `engine_down`, and learn whether running the same command again can help. A start that queued says `reason: queued · retry: no`, on exit 0 too. The exit codes are unchanged, and docs/exit-codes.md lists every token.
- `skein.toml` names its fleet with `fleet = "acme"`. `project = "acme"`, its name until now, still works in this release: `skein fleet check` warns of it, and v0.7 refuses it. A file that sets both is refused.
- `skein agent show` says the fleet's name, and `--fleet` always names a fleet.
- **`skein` on its own at a terminal opens skein's terminal app**, in place of the command menu. It lists every fleet skein knows with what needs you first, oldest first, and `/` finds an agent in any of them. In a fleet's folder it opens that fleet's screen. The commands it shows and runs are typed ones, with `--fleet`. Off a terminal, or in an agent's session, `skein` prints its help. `skein tui` is refused with `skein tui: gone in 0.6, skein alone opens the app`. A SIGINT ends the app quietly with exit 0, leaving the terminal as it was.
- **A fleet's screen in the app** says how many agents run, wait, are off or down, who needs you and why, and what happened since you last looked. It lists the agents that run with their state and for how long, and the others with what to do about each. An Agents row opens them as a tree by who leads whom. ↵ on a row that needs you takes you into the agent's session, to the agent's own screen where it has stalled, or to the start that a limit is holding. When nothing runs, or its queued agents won't start by themselves, the first row starts the fleet. It also counts the settings warnings that `skein fleet check` prints. Agents it could not read are counted apart, never as not running.
- **One rule says who needs you**, in the app, `skein agent`, `skein fleet show`, their `--json`, and the morning report. It includes a start held by a limit only a person can lift (the cap, a team's share, a kind's max, the machine's cap, memory, the disk, a failed setup step) and the Engine being down. A start queued behind its lead or an account's limit, and a paused or stopped agent, never count. The report also lists a stalled job slot.
- **Start an agent from the app.** "Start one agent" lists only the agents a start can act on. With no room, the app says which limit is full (the fleet's, the team's, the kind's or this computer's) and offers to pause an idle agent and start yours in its place, or to queue it. The exact commands show before enter runs them, and a start under way says how long it has run. In an agent's session the app shows the command and runs nothing.
- **Make a new fleet in the app**, with `n` or the "+ New fleet …" row: where it lives, who is on it, what it writes, then setting up. Nothing is written until the last step, which writes the roster and the run log.
- **A This computer screen in the app** (`m` from Fleets): the Engine, the accounts and what the active one has used, the free disk and the folders you list as `watch` under `[disk]`, the data and the age of its backup, who holds each job slot and who waits, and which agents run without permission prompts. The Engine's page starts, restarts and stops it and shows its log. A stop while agents run keeps the Engine up unless you type their count, and then pauses them first.
- **Starting and stopping agents decides whether the Engine looks after a fleet.** `skein fleet start` and `skein agent start` hand it over: from then on an agent that waits for room, or falls, is started without another command. That ends when no agent runs or waits: after `skein fleet stop`, or when the last one is stopped or paused. An agent that `fleet stop` leaves up over unsaved work keeps it going. `skein agent start NAME` in a fleet the Engine does not yet look after starts that agent alone, and `skein agent` says why the others stay off. `fleet start` installs no login unit and says whether the Engine starts at login; a unit an older skein installed stays until `skein engine disable`. `up --watch`, `--once` and `--watch-binary` are refused.
- `skein fleet start` starts a fleet again when the Engine has stopped running it after 5 failures in 30 minutes. Before, handing the fleet over again did nothing, and only a restart of the Engine brought it back. An agent's hand-over of such a fleet is refused, so a crash loop stays stopped until a person has looked. `skein agent` and `skein engine` say since when, and name the command.
- `skein fleet start` and the other commands that start and stop agents print each agent's line as it happens, not all at the end. What was refused or queued still comes last.
- New: a fleet the Engine doesn't keep is said. While one of its agents runs or is queued, `skein agent` says that nothing restarts them, why, and the line that hands the fleet over (`notKept` in `--json`), and after 3 minutes each agent that leads it is told once, in its inbox. `skein log now` no longer loses a line when no loop takes it: it says `held, not written` and why, and exits 0 where it exited 4, and the fleet's next loop writes the line. A line held 10 minutes is told once to the agent that wrote it, and `skein agent` says it until it's written (`runLog`). Neither notice starts or wakes a paused or stopped agent: it waits until the agent runs.
- Changed: `skein agent send` says in its last line whether the note is posted. Once the note is in the agent's inbox the line opens with `the note is posted`, also where the agent could not be woken: it then says `needs you`, why, and not to send the note again, where it said `refused` and `nothing was done`. The exit codes are the same.
- `skein agent attach <name>` takes you into the agent's terminal. From inside tmux it switches your client to it. Superset shows the session in its own window. With no terminal, with `--no-input` or `--dry-run`, or in an agent's session it prints the line to run, as before, and it does so for a session its launcher can't take you into.
- `skein agent` says on an agent's row when its last call was refused, by a permission rule or the auto mode classifier, and its lead gets one note once the agent goes idle on it. The step's record of a shell call no longer holds any of its command, and nor does the record of its permission dialog, so a note about a stall or a wait names the tool only.
- `skein fleet report` with no `--since` now starts where you last looked at the fleet in the app, and at 18:00 only where you never did. `--check` still judges from 18:00.
- Fixed: an agent that compacts in the middle of a turn no longer reads idle until its next prompt, and a start that makes room never pauses an agent whose own session record says busy.
- Fixed: `skein agent` no longer shows an agent as working when its turn ended while the Engine was stopped or restarting, as during an install. It shows idle, and says nothing of how fast an idle agent's context rises. The turns that end meanwhile are kept in one file for each session.
- On a loaded machine `skein agent` no longer waits for its own read of the fleet: where the Engine's reading is past 15 s and a live read has not ended within 3 s, it answers from that reading, up to two minutes old, and says its age first. Its git checks beside a reading are cut off at 1.5 s and said unread; and one unread context no longer stops the Engine keeping a new reading.
- **The Engine runs each fleet's rounds inside itself**, where each fleet had a worker process with its own memory. In `skein agent`, the cost line's CPU, bytes and processes are the whole Engine's. `worker_memory`, `worker_gc` and `worker_profile` under `[engine]` now do nothing, and `skein fleet check` and `skein doctor` name the line to delete. `skein doctor` also prints every key in machine.toml that skein does not know. `SKEIN_WORKER_PROFILE` and `skein engine worker` are gone. If a fleet's rounds have not ended 30 s after the Engine was told to stop, or the fleet was let go, the Engine's log names it and the stop goes on.
- `skein engine` says what runs in each fleet by its count line, "6 running (2 need you) · 10 queued · 11 off · 1 down", in place of "Fleets it keeps", and says when a fleet's queue stopped and what starts it again. In `skein engine --json` a fleet has `running`, `queued`, `off`, `down`, `unread_agents`, `needs_you` and `queue_stopped_at`, and no longer `kept` or `since`.
- **`skein engine stop` is refused, exit 5, while agents run**, and names them, also those outside their launcher and in fleets the Engine does not look after. An agent whose state is unread counts as running, and a registered fleet whose `skein.toml` can't be read is counted from what the Engine and the launcher hold; where one runs, `--with-agents` stops the Engine and leaves that fleet's agents open. An agent started while the stop is under way is not counted. `--with-agents` stands them down first, after you type `stop` (`--yes` with no terminal). `--pause-first` pauses the idle ones first, and names each session it can't pause and then stops nothing. A stop waits up to 30 seconds for a fleet's work that is still ending, where it failed after 10, and so does `skein engine restart`. `skein engine logs` is the new name of `engine log`, with `-f` to follow it.
- On macOS and Linux, `skein engine enable` makes the Engine start at login and `skein engine disable` stops that; neither starts or stops it now. `skein fleet init` leaves start at login off once you turn it off. `skein engine` says whether start at login is on, and apart from that whether the running Engine was started at login or by hand. It used to say off for one started by hand.
- **New: `skein data`** shows each database's size, how old its newest backup is and whether the store answers. `skein data backup`, `data restore` and `data export` sit under it, each with `--json` for its plan. `data restore` asks you to type the backup's name, `--yes` takes a backup older than the database only when `--backup` names it, `--machine-db` restores the machine's own database, and `data export --to` writes to a folder you choose. `skein prune` says how much it would free and asks first. An agent can no longer run `prune`, a dry run included.
- Fixed: a second restore of a database in the same second is no longer refused. Each restore keeps the database it replaced under a name of its own, and writes over none.
- New: machine.toml can name this machine's launcher, `kind = "tmux"`, `"superset"`, `"orca"` or `"claude"` under `[launcher]`. It is over the roster's, so a roster that names a launcher this machine does not have starts its agents here with no edit to skein.toml. `skein doctor` says which launcher is used and which file named it.
- `launcher = "orca"` runs an agent as a terminal in Orca, the desktop app. Orca must be running and must know the repo (`orca repo add --path <main clone>`): skein opens no app and adds nothing to it, and a start that needs either says so. A terminal skein did not make is never typed into or closed, and while Orca does not answer its agents are unread and nothing starts in their place. We have tried it briefly with two agents, on Windows only.
- After a restart, opening an agent's old tab in Superset no longer runs a second copy of it, and Superset still marks each agent's tab as working, needing you or done. A start puts the agent's old tab away once the new one is there; nothing that runs in it is ended, and the start's line says how to open it again. A shell of yours that runs in an old tab stays, and so does a tab of your own in the agent's workspace. An agent an older skein started can still come back if you open its old tab before the next start: close that tab once. Tested against a stand-in, not yet in Superset itself.
- `skein doctor` now names each running agent that a switch of account left with no Remote Control link, or on it under its own name alone, and why, in the words `skein agent` uses.
- skein no longer knows `make`, `task` or `go test` by name. A job in machine.toml says which commands take their slot themselves (`own`) and which run at once with no slot (`quick`, less `quick_except`). A `skein job` started inside a run that holds a slot of the same queue runs at once in that slot, where it waited behind its own wrapper, and says which `own` line to add, as `skein doctor` does after. `quick_packages` is still read, with a warning, and is refused from v0.7. A command that starts a `skein job` of its own, such as a push gate, goes under its job, or an agent is told to wrap it:

  ```
  [jobs.check]
  own = ["Bash(npm run verify *)"]   # your command here
  ```
- A heavy command wrapped in the wrong job is refused wherever the wrapper's own flags stand: `skein job --shell build -- <a test run>` rode in a build slot, since the flag was read as the job's name.
- A heavy run can outlast the call that starts it: `skein job <name> --detach -- <command>` starts it in a session of its own and prints its id at once, and `skein job wait <id>` says how it ended, with the last of its log, and exits with the command's own status. A gate longer than a tool's time limit is read from a later call and not run again. `wait --timeout 9m` bounds one wait, and a run's exit and log are kept for a week. On Windows an agent's session can use it once its tmux server was started by this version.
- On Linux, a command run by `skein job` can now signal only the processes of its own run, as on macOS. It takes Linux 6.12, or a kernel with the same fixes. An older one runs the job as before, and `skein job` and `skein doctor` say in one line that it isn't held. Inside a held run, `sudo` and other programs that run as another user get no extra rights. A job that has to signal other processes, a restart or a deploy, sets `signals_outside = true` under its `[jobs.<name>]` in machine.toml.
- A fleet names the tiers that prove a tree, as `tiers` under `[runs]` in skein.toml; they were skein's own ten, whatever the fleet. A train line in the run logs proves a tree only when it holds each of them. With `[runs]` or `land_requires` and no tiers, no train line proves a tree: `skein proven` says no, a push that `land_requires` holds is refused, and `skein fleet check`, `skein agent` and `skein doctor` print the line to add:

  ```
  [runs]
  repo  = "acme/hq"                 # the line you have
  tiers = ["race", "vuln=reused"]   # your train's own tiers
  ```
- Changed: skein asks GitHub far less. A fleet's NOW lines are written to its run log every 5 minutes, not every minute, and a write no longer asks for what an earlier one answered: about 9 calls where it was 12 and 3 more for each team. A fleet's run log asks at most 100 times an hour, and a write that would pass that waits with its lines kept. Once GitHub says the login's hourly calls are used up, skein asks nothing before the reset GitHub names, and `skein agent` (`forgeLimit` in `--json`) and `skein doctor` say until when. A line not written is told to its writer, and to their lead, after 10 minutes.
- An agent past its share of GitHub calls keeps its sign-in: `gh auth token`, the git credential helper, `gh config`, `alias`, `completion`, `help`, `version` and any `--help` or `--version` ask GitHub nothing, so they are no longer counted or refused.
- A refusal for the share says when the agent's next call goes through; `skein fleet show` names an agent past its share, its lead is told once, and `[forge] share` and `cache` are in docs/configuration.md.
- `skein log now --body-file <file>` takes the line from a file (`-` for stdin), so a line that names a command isn't refused by a harness's deny rule. A NOW line now holds at most 8 KiB, and one that looks like it holds a secret is refused.
- Fixed: a roster clone with a local edit is brought up to date when the pushed commits do not touch the edited file. The edit stays, and `skein agent` still names it. When a pushed commit does write a file you changed, or one git does not track, nothing is merged and the note names the file the merge waits on. An ignored file counts too: git would have replaced it without a word.
- Fix: what an agent makes is no longer writable by its group. An agent's session took the umask of the tmux server or shell that hosts it, and under 0002, common on Debian, any account in the group could change the agent's files. skein now takes that right away as each agent starts, on tmux, ssh and Superset; a stricter umask is kept. An agent that already runs gets it at its next start, and a clone or worktree that skein makes itself still takes the umask skein runs under.
- `skein doctor` names each worktree, main clone and state folder that its group or others can write, with one `chmod` line that mends them all.
- `skein fleet init` on Windows names the run log `docs/runs/<date>.md`, as on every other system. It printed it with backslashes.
- On Windows, the Engine's handle count no longer climbs with every read of its records that takes the newest or first few rows: DuckDB left four semaphore handles open each time. Reading a 2,000-row page of events from a large record takes a little longer (about 21 ms where it was 4 ms, over 200,000 rows).
- Fixed: on Windows, a file in place of the folder of unsent hook events is reported, and no longer read as no events waiting.
- `skein --fleet` with a name skein doesn't know, and no command, is refused with exit 2 where there is no terminal too. It printed the help and exited 0.
- The push gate reads more lines the way a shell runs them. Where it can't tell what a line that may push will run, or which folder it runs in, it holds the line and says how to write it.
- `skein help` groups its commands by what they act on, then this computer's and the agents' own, lists each one's verbs, names each command renamed in 0.6, and lists the exit codes once. Each command's line is short and says it plainly, every noun's `list` is shown, `skein warm` is left to agents, `skein completion` is shown, and the flags that only refused (`start --branch`, `run --branch`, `usage --resources`) and `skein hook list` are gone.
- A command you type now says first which fleet it acts on and what that fleet does, such as `acme   6 running (2 need you) · 10 queued`, and says so when the Engine is down or its counts are unread. If something other than your folder picked the fleet, the next line says what. `--json`, `--format` and `--quiet` print none of it.
- `skein agent start` exits 0 when the agent has to wait, where it exited 5: it says what holds the start, that it starts by itself, and a `skein agent pause` line for each idle agent whose room it could take. A script that read exit 5 there reads `reason: queued` on stderr instead.
- A failed start ends on the line that tries it again, and starting an agent that already runs says how to talk to it.
- A warning that says the same of many agents prints once, with how many and which.
- `skein engine` opens on since when the Engine is up, how it was started and what it does for itself, and a refused `skein engine stop` lists each agent that still runs.
- Leaving the app no longer shows a banner of quotes and underscores on a terminal without Unicode (a Windows console not set to UTF-8), and the version is printed once, not twice.
- The app's help names keys as the key bar does (↵ ↑ ↓ ← →), and no longer lists a move between tabs where Fleets is the only one.
- The app says a fleet is running after a start that started an agent and left none paused, and takes it back once the count of running agents changes.
- `skein fleet start` leaves paused agents paused, and now says so: how many they are, and that `skein agent start NAME` starts one. When it starts nobody it says "nothing was started" and why, in place of "started 0; the roster runs", and the app says the same. Its row for a fleet whose agents are all paused says that a start starts none of them. In `--json` each agent left paused is listed as `parked`.
- `skein fleet list` says first what needs you in every fleet, the longest wait first, and then each fleet by its count line, such as `6 running (2 need you) · 10 queued`, with its roster.
- `skein doctor` prints one line a topic: past three, agents are counted, and a warning that holds for many agents is said once with how many. `--json` still has each. The policy file to install is last.
- `skein fleet check` says a retired name that several files use once, with the count and the files.
- A folder pasted with quotes round it into New fleet is shown and kept without them.
- Changed: a command of one agent with no name, or an empty one, exits 2 on the reason `no_name` and says what to name. `skein agent start` with no name says `name an agent. The whole fleet: skein fleet start`, so a script whose `$NAME` came out empty never starts or stops the fleet. `skein agent stop --team ""` is refused the same way.
- Changed: in an agent's session `skein fleet start` and `skein fleet stop` act on that agent and the agents under it, and say so. `skein fleet start` acted on every agent, and `skein fleet stop` was refused to any but a top agent. The Engine leaves off the agents outside that tree who are down, and the start names them. A top agent and a person still act on every one.
- Changed: `--apply` from a person does nothing, and a line on stderr says so: `--apply isn't needed: skein acts without it. From v0.7 it's refused.`
- Fixed: `skein agent --unmanaged` said no session ran that skein did not start where Claude's session list could not be read. It says `unread`.
- skein no longer says that the Engine "keeps" a fleet: one the Engine doesn't look after is said as that, in `skein agent`, `skein doctor` and the notes to its lead, with the line that has it do so.
- In the app, on macOS and Linux, Enter on the Engine's "Start at login" row turns it on or off, running `skein engine enable` or `skein engine disable`.
- `skein agent stop` refused over unsaved work says `not stopped: unsaved work`, then what the stop check answered, a line each, that nothing was touched, and the two ways on: `skein agent pause` closes the agent with its work as it is, or a note has it save its work and stand down. Work that couldn't be checked is said as that. The exit, 5, and `reason: unsaved_work` are the same.
- **One command sets up a new fleet.** `skein fleet init` writes a new `skein.toml`, installs skein's Claude Code plugin and registers the fleet, where before you ran it a second time for the last two. A `skein.toml` that is there is never written over, and a name another fleet on the machine has is refused before anything is written, in the app too. Where the list of fleets can't be read, nothing is written either.
- `skein fleet start` does the same steps where they are still missing, as in a clone on a second machine. Its dry run shows each one as a line, the policy floor among them.
- On a Mac, `skein fleet start` removes the fleet's own login item from before the Engine, which ran a command skein no longer has.
- A fleet you make in the app is ready to start: the app does these steps too.
- `skein agent send A B C "text"` sends the note to each of several agents: one that is refused does not hold the others, each has its line, and the exit is the first one's that got no note, else the first one's that was not woken. With names alone the text is read from stdin. `--decides` and `--withdraw` take one agent.
- `skein agent send NAME --held --dry-run` lists every note held for the agent, where it listed only yours, marks the ones you can `--withdraw`, and says what delivering them would do. It takes several names too.
- The warning about `idle_timeout = never` with no `park_after` says in one short line what will happen and what to set.
- Fixed: `skein fleet start` typed again while the Engine was starting the fleet's waiting agents ended on `the fleet moved since this plan, so nothing was applied: run it again`, exit 4. It now says the fleet moved, plans once more from what runs then, prints that plan and applies it. An agent stopped in between stays stopped. A fleet that moves a second time is refused as before.
- Added: the last step of the app's new fleet names the files it wrote that aren't committed, and the git lines that commit them.
- In the app, ↵ on an agent opens its own screen: from the Agents tree, whether it runs or not, from a needs-you row of Fleets, and from the row of a stalled agent on its fleet's screen. It says what the agent asks or is held at and how full its context is, and has a row for each thing you can do. Reply here sends a note to an agent at its prompt, or answers a question skein kept while you were away. An agent held at a dialog offers its session alone, since a note would not reach it. A stalled one offers a nudge, which you see before it is sent. Its log shows the last 20 things it did, Pause and Stop run from there, and one that is not running has Start. Talk to it goes into its session: in tmux you come back to the same screen, and Superset opens it in its own window.
- Fixed: `skein fleet start --dry-run` ends on `dry run, nothing started`, as every other dry run does. It stopped after the plan's last warning or note. With `--json` the line is on stderr, and stdout is the one object it was.
- skein says a few things in plainer words: a repo Orca does not know gets the whole command to paste, `skein agent` says when Orca isn't running and says "Here" for the folder you are in, and the app says when it is not looking after a fleet and when it cannot tell whether an agent is still open.
- Fixed: `skein agent start NAME --dry-run` exits 1 while Claude's session list can't be read, as `skein fleet start --dry-run` does. It exited 0, saying the start would be refused, though no plan could be made.
- Changed: a flag means one thing on every command that takes it. `skein data restore --machine`, which restores the machine's own database, is `--machine-db`, since `--machine` is a machine's name.
- Changed: `skein job history --since` takes what `skein fleet report --since` takes: a time such as `18:00`, a length such as `24h`, or a date and time. It took a length alone.
- Fixed: after a reboot, an on-demand agent whose restart found no room as it launched could be left down for good. It now starts once there is room.
- Fixed: `skein agent` and `skein fleet show` no longer answer from a reading the Engine took before your last command. After a start or a stop that the Engine applied, or a round that could not read the fleet, they read it live. An answer from the Engine's reading now also says which notes wait for an agent and why an agent is off, as they are when you ask.
- Fixed: `skein fleet stop` and `skein agent stop` on a machine where the Engine never ran end done when nothing is running. They no longer fail because there is no Engine to hold the agents down.
- Changed: `skein engine stop --park-first` is `skein engine stop --pause-first`, as `skein agent pause` is the command for one agent. It does what it did, the app's own stop types it, and the old name is refused with a line that says the new one.
- `skein agent` says one fact beside each agent's state: what it needs of you, what holds its start, since when it is down, or its context. `skein fleet show` still gives each agent's model, effort and account.
- `skein agent --team <team>` shows one team, and `skein agent --all-fleets` shows every fleet skein knows. `skein agent --plain` prints one line an agent, for a script.
- A tree taller than your terminal folds a team into one row that counts its agents, and names the line that shows them.
- Fixed: A typed `skein agent start` held because a check could not be read, such as a lost usage table, ends 1 and names what it could not read; only a start that waits for room ends 0.
- `skein agent add`, `import`, `remove` and `rename` with `--json` also answer `agents`, the changed agent with its result, reason and retry, as the verbs that start and stop one do, and they name the fleet. A rename's agent is by its old name. Everything they answered before is still there.
- Fixed: the app counted a fleet's failing notices, and an agent's second need, among those that need you, so its count could be higher than `skein agent`'s. Both are still listed.
- An agent now reads its issue whole. The pickup skill told it to run `gh issue view <number> --comments`, which in an agent's shell prints the comments and never the issue's own text, so an agent could start without seeing what was asked. The skill now names two reads: the issue, then its comments.
- Fixed: starting a fleet whose loop had stopped could start it and still say that nothing was done.
- `skein engine stop --pause-first` (it was `--park-first`) looks again at what runs after its pauses, then stops the Engine in one go.
## v0.5.2 (22 December 2026)

skein does much less while nothing happens, and it runs on Windows itself for the first time, as a preview.

This is the first 0.5 to download. v0.5.0 and v0.5.1 have a tag and were never published: v0.5.0's release run was red on macOS, and v0.5.1's Engine for ARM Linux did not link. What they changed is new here too, and their own notes say it, [v0.5.0's](https://github.com/birdtable/skein/blob/v0.5.0/.changes/v0.5.0.md) and [v0.5.1's](https://github.com/birdtable/skein/blob/v0.5.1/.changes/v0.5.1.md). The list below is what came after them.

- **The Engine starts again after a crash.** On Linux and macOS a kill, a crash or a power cut left a socket file behind, and no Engine started until a person removed it.
- **Idle agents come back to Remote Control.** After a switch of account, skein links them again by itself. This has not been tried with a real switch yet.
- **On macOS a heavy job can signal only its own processes.** A job that restarts or deploys something there needs `signals_outside = true` in machine.toml.
- **A push from a folder made in the same line is refused**, for an agent, whatever the phase: make the folder in a call of its own, then push.
- **Each fleet still has its own worker process**, as before. Don't set `SKEIN_ENGINE_LOOPS`: no agent starts with it.

skein and skein-engine speak door 45: install both together, since a pair of different releases refuse each other, and restart the Engine after you update.

**Before you update: make a backup.** The first 0.5 raises the version of skein's databases the first time its Engine opens them, and an older skein-engine does not start on them. To be able to go back, run `skein backup --to <folder> --apply` first, with the version you have. To go back, `skein restore` is not enough, since it needs the older Engine running. Stop the Engine (`skein engine stop --apply`), put the older programs in place and check the Engine is still stopped. In skein's state folder (`~/.local/state/skein`, or `$XDG_STATE_HOME/skein`), move `_machine/machine.duckdb` and each `<project>/fleet.duckdb`, with any `.wal` file beside them, somewhere safe. Copy the backup's `machine-<time>.duckdb` to `_machine/machine.duckdb` and each `fleet-<project>-<time>.duckdb` to `<project>/fleet.duckdb`. Then run `skein engine start --apply`. What was recorded since the backup is not in it.
These steps come from reading the code; nobody has tried them from end to end yet.

- Fix: on Windows skein waits, for a bounded time, until a command it ended has exited. Before, the command could still write to a file for a moment.
- On macOS a command run by `skein job` can signal only the processes of its own run, so a test that kills by a wrong number no longer ends skein, your agents' sessions or your terminals. Where macOS can't hold a command to that, `skein job` refuses to run it and says why. Inside such a run macOS also refuses `ps`, `sudo` and a program that starts a sandbox of its own. A job that has to signal other processes, a restart or a deploy, sets `signals_outside = true` under its `[jobs.<name>]` in machine.toml.
- On Linux and Windows a job runs as before, and `skein job` now says in one line that its command can signal any process of yours.
- A start is no longer refused for memory that running agents already hold: only a start still coming up is counted on top of what the machine reads.
- A list of sessions that tmux could not give is now unread, not a list with no sessions in it.
- Fix: a `[jobs]` rule that holds a command, and the answer to a denied `pkill` or `killall`, know their program in any case. An `except` or `proves` rule still names its program as it is written.
- The push gate reads a line's folders, wrappers and shells through go-shell v0.4.0. A line with `env.exe` or `bash.exe` in it is read as one with `env` or `bash` is, where v0.5.1 asked for the lower-case name. Two names of one folder, by a link, a `..` or another letter case, are compared by the disk. An agent's push from a folder the same line makes is refused, whatever the phase: make the folder in a call of its own, then push.
- `skein engine` no longer names itself as why the Engine is up. A round of the Engine's rest that
  fell while it was answering could say "skein engine is connected" in place of the real reason, or of
  when it stops.
- After a switch of account skein links each idle agent to Remote Control again without a person. Claude Code 2.1.347 stopped taking a name after `/remote-control`, so skein's line reached agents as a message and linked nothing. skein now types the bare line, answers the "Enable Remote Control" dialog on tmux, ssh and Superset, and logs `relinked` only once it sees the link. The agent comes back under its own name; with `approve_moves` on, skein then parks and resumes it to give back `<project> · <agent>`. `plan` and `status` name each agent with no link or the short name, and `status` says when a session waits for you to choose its account. This has not been tried with a real switch yet.
- Fix: on Linux and macOS the Engine starts again after a crash or a kill. Before, the socket the old one left behind made each new Engine refuse to start until a person removed it. A socket that a program still answers at is refused as before.
## v0.5.1 (22 December 2026)

skein does much less while nothing happens, and it runs on Windows itself for the first time, as a preview.

This is the first 0.5 to download. v0.5.0 has a tag and was never published, since its release run was red on macOS, so what it changed is new here too: [its own notes](https://github.com/birdtable/skein/blob/v0.5.0/.changes/v0.5.0.md) say it line by line, and the list below is what came after it.

- **The Engine acts when something happens.** A crash, a finished turn or a note reaches the one agent it is about, at once; the round over the whole fleet is only the backup. The Engine stops by itself once nothing has needed it for five minutes, and a command that needs it starts it again.
- **Sending and looking are cheaper.** `skein send` plans from what the Engine last read, and `skein status` starts no git for a clone in which nothing moved. Each open database has lost four threads for each core.
- **A fix for every system: the push gate.** Since v0.4.0 it judged the folder a session sat in, not the one the command ran in, so a push could pass a hold, or be refused by the wrong one. Each command is now judged in the folder it runs in. A push whose repo is set apart from its folder, and one run through `skein job`, are held where a plain push is.
- **One folder, one agent.** A session is known by the folder it works in, however its path is written, and one in a folder below the agent's is seen too. No second session starts beside it, and `prune`, `remove` and `rename` leave its files alone.
- **Less goes unsaid.** A start that ran though its launcher failed after it is kept in the ledger, a day's run log goes on when it is full, and a changed file that holds a roster's clone back is named.
- **Windows is a preview.** It runs a fleet, built from source with a tmux such as psmux. Some of skein's tests still fail there, and v0.5.0's notes say what is not proven. WSL is still the tested way.

Not in this version, though v0.5.0 said it would be: each fleet still has its own worker process. The code that moves it into the Engine is here, switched off, until it has run for longer.

skein and skein-engine speak door 44: install both together, since a pair of different releases refuse each other, and restart the Engine after you update.

**Before you update: make a backup.** The first 0.5 raises the version of skein's databases the first time its Engine opens them, and an older skein-engine does not start on them. To be able to go back, run `skein backup --to <folder> --apply` first, with the version you have. To go back, `skein restore` is not enough, since it needs the older Engine running. Stop the Engine (`skein engine stop --apply`), put the older programs in place and check the Engine is still stopped. In skein's state folder (`~/.local/state/skein`, or `$XDG_STATE_HOME/skein`), move `_machine/machine.duckdb` and each `<project>/fleet.duckdb`, with any `.wal` file beside them, somewhere safe. Copy the backup's `machine-<time>.duckdb` to `_machine/machine.duckdb` and each `fleet-<project>-<time>.duckdb` to `<project>/fleet.duckdb`. Then run `skein engine start --apply`. What was recorded since the backup is not in it.
These steps come from reading the code; nobody has tried them from end to end yet.

A build of v0.5.0 updates with no such step: the databases and the door are the same.

- `skein remove` names the files git ignores in the worktree it deletes (an .env, a build folder), in its dry run and again just before. Where that list cannot be read, the worktree stays and remove says why.
- A folder named in another case is now read as the one folder it is, where the system says so, as on Windows. A clone written `c:\code\fleet` in machine.toml and found as `C:\Code\Fleet` read as two, so the watch could fast-forward the main clone a roster's agents work in, which it leaves alone, and a roster opened by such a path said nothing of being behind its origin.
- When a roster's clone is behind its origin and a person has changed a file in it since the watch last read it, each round now names that file (`skein.toml is changed and not committed`). It said the clone had changed while it was read, at every round, and never which file to commit.
- A watch no longer takes a folder skein makes for itself for a change of the config. On Windows `State`, `Cache` and `plugins` are in the folder machine.toml is in, so a first watch ran a round that said `changed: ` and that folder, with nothing in the config changed. It now watches `machine.toml` and `machine.md` there by name.
- Each database the Engine holds open no longer carries DuckDB's async threads, four for each core (48 on a machine of 12). With several fleets the Engine runs far fewer threads and takes a little less memory, and its reads and writes work as before.
- On Windows, skein no longer warns that an agent's hooks can't run for want of `/bin/sh`: Git runs them with its own shell. A hook manager or `node` installed as `.exe` or `.cmd` is found on the PATH.
- `task release` on Windows now runs changie and writes the batch. It says `batched` only after changie worked, on every system.
- A day's run log takes lines past about 760 KB, where skein stopped writing them for the rest of the day. It is read whole up to 1 MiB, and a full day's log goes on in a further file of the day, `2026-12-09_02.md`, which is read as the newer one. While the fleet's writes fail, `skein log now` says the line is held and not written, since when and why, and after 3 minutes the lead of an agent whose line waits is told.
- The ledger takes the line that says a lead was told of a hook that cannot run, so the lead is told once and not again at every start. The list of skein's own action words, which a ledger verifier reads, now holds `orchestrator` and `given` too.
- The push gate now holds a push whose repo is set apart from the folder it runs in.
- skein reads Claude Code 2.1.355 as tested: its session list has the keys and types of 2.1.312, so `status` and `doctor` no longer call a machine that runs it untested.
- skein now knows a session by the folder it works in, however that folder is written. One started by hand in an agent's folder under another letter case (`c:\` for `C:\`) is the agent's to `skein start`, `status`, `prune` and `remove` where the system says the two are one folder, so no second session starts beside it. A session in a folder below the agent's, which `prune` and `remove` did not see, now keeps the agent's files, with the ones git ignores in its worktree, and is named; a start beside one goes ahead, and its plan says so in one line.
- A push or a denied command after `skein job <name> --` is now held: the gate did not read it.
- The push gate reads more ways of naming a program on Windows.
- After the Engine has stopped by itself because nothing needed it, the next command that starts it no longer has every fleet read at once. A fleet is read when something of it moves, or at its safety round, and at once where its config, its ledger or a session moved while the Engine was down.
- Fix: on Windows the push gate judges a push in the folder it runs in where the line goes up from a folder on a drive. `cd 'C:\a\b' && cd ..` was read as the session's own folder. A path that climbs above its drive, such as `../../../tmp/x`, is one only Git Bash can place, so the push is refused, and the answer says to name the folder with its drive. Also there: `/c/repo` is read as `C:/repo`, Git Bash's default.
- While the list of projects can't be read, as when the Engine is down, a command that `SKEIN_PROJECT` names a fleet for stops and says so, where it ran on the `skein.toml` in the current folder though that was another fleet's. Every command that takes `--apply` waits up to 10 s for an Engine that is being restarted, as `skein send` does; the `skein engine` commands don't.
- A start whose session ran though its launcher failed after it, as where tmux could not label or close it, is now kept in the ledger with what failed, so no later round starts the agent a second time. A line the ledger does not take is warned of in the output of the round or the command.
- A session in an agent's folder is known by the short name Windows keeps for it too (`BUILDE~1` for `builder-2`), to `skein start`, `status`, `prune` and `remove`. `skein rename` no longer moves a worktree another session works in or below: it refuses and names the session. A clean `skein stop` deletes none of its agent's old scratch while another session works in the agent's folder.
- On Windows, the fix skein prints for a config file it will not read now says a step needs an administrator, not root.
- A proof's line that says `load=unread`, as one made on Windows does, is read again: its tiers' seconds were dropped with it. The load stays not read, never 0.
- A round set off by one agent's event no longer reads the whole fleet as running outside skein's launcher, which left every agent alone until a later round.
- A tool call that waits out an Engine restart keeps its own time for the answer. An Engine that came back late in the 10 s wait could have the call refused as slow.
- Fix: the push gate and a deny rule know the program they name in any case, with `.exe` or without.
- `skein engine stop` no longer spends 5 seconds waiting on its own fleets' workers before it tells them to end. On a busy machine that wait could make the stop fail with `process <pid> still holds the Engine's lock` though the Engine was stopping.
## v0.5.0 (22 December 2026)

skein does much less while nothing happens, and it runs on Windows itself for the first time, as a preview.

- **The Engine acts when something happens.** A crash, a finished turn or a note reaches the one agent it is about, at once; the round over the whole fleet is only the backup. The Engine stops by itself once nothing has needed it for five minutes, and a command that needs it starts it again.
- **Sending and looking are cheaper.** `skein send` plans from what the Engine last read, `skein status` starts no git for a clone in which nothing moved, and a long history reads whole again.
- **A fix for every system: the push gate.** Since v0.4.0 it judged the folder a session sat in, not the one the command ran in, so a push with `git -C` or after a `cd` could pass a hold, or be refused by the wrong one. Each command is now judged in the folder it runs in. A push whose repo is set by `GIT_DIR` or `env -C`, or one run through `skein job`, is not read yet; that comes in v0.5.1.
- **Your files are kept.** A clean-up no longer takes the files of a session you started by hand in an agent's folder whose path you wrote in another letter case. A session in a folder below the agent's is still not seen: look before you remove an agent. That comes in v0.5.1.
- **Windows is a preview.** It runs a fleet, built from source with a tmux such as psmux. At the last full count 277 of skein's tests failed there, and the acceptance suite was not counted; the notes below say what is not proven. WSL is still the tested way.

Not in this version: each fleet still has its own worker process. It moves into the Engine in v0.5.1.

skein and skein-engine speak door 44 in this release: install both together, since a pair of different releases refuse each other, and restart the Engine after you update.

**Before you update: make a backup.** v0.5.0 raises the version of skein's databases the first time its Engine opens them, and an older skein-engine does not start on them. To be able to go back, run `skein backup --to <folder> --apply` first, with the version you have. To go back, `skein restore` is not enough, since it needs the older Engine running. Stop the Engine (`skein engine stop --apply`), put the older programs in place and check the Engine is still stopped. In skein's state folder (`~/.local/state/skein`, or `$XDG_STATE_HOME/skein`), move `_machine/machine.duckdb` and each `<project>/fleet.duckdb`, with any `.wal` file beside them, somewhere safe. Copy the backup's `machine-<time>.duckdb` to `_machine/machine.duckdb` and each `fleet-<project>-<time>.duckdb` to `<project>/fleet.duckdb`. Then run `skein engine start --apply`. What was recorded since the backup is not in it.
These steps come from reading the code; nobody has tried them from end to end yet.

- machine.toml's new `[push] gate = "light"` makes a branch push's hook run only the checks that start no compiler, the secret and name checks and the read-only scans, and leave the tests, the systems' lists and lint to the hosted run, which the hook's summary names as left to hosted CI. Unset, or `"full"`, the hook runs what it ran before. `SKEIN_PUSH_GATE` sets it for one push.
- `skein up` and `skein plan` fetch the phase file while they read the fleet, not after it, so a fleet with a phase no longer waits for that fetch before its plan: about 0.9 s of up on a machine with four fleets. They still read the phase as the remote holds it now.
- skein engine says each route's median and 99th percentile of its latest calls beside its mean and longest, in its text and in --json (p50_ms, p99_ms), so a tool call's answer can be held to both.
- A round that parks an agent to make room, asks one to stand down or closes one's pane now reads that agent again just before it acts, and where the agent has taken a turn or been resumed since the round's read, it closes and asks nothing and says "left as it was: read again before ...". A restart closes its dead pane only after its launch check finds no session of the agent running, so a restart held because the agent runs closes nothing.
- skein now runs on Windows itself, built from source, with a tmux such as psmux (`launcher = "tmux"`). This is a preview: it runs a fleet, but some of skein's tests still fail there. Not proven on Windows yet are making each agent's worktree, cloning a missing repo, pruning a removed agent's state folder and the fast-forward of a roster's clone. A known issue, seen once in a test, cause unknown: closing a database did not return. An Engine that is stopping now gives a close 4 s and then ends by itself, so it no longer hangs on one. No release archive is built for Windows yet and no CI run tests it; WSL is still the tested way. Its folders are under `%LOCALAPPDATA%\skein\`: `machine.toml` there, the state folder in `State\`, the cache in `Cache\` and the run folder in `Run\`, and no `XDG_*` variable is read. Three things are not there yet. There is no login service, so the Engine runs until the session of the console that started it ends. The gate refuses every PowerShell tool call, since it reads no PowerShell line, so agents use the Bash tool. On psmux v3.4.0 how a session ended is unread, never 0. docs/wsl.md says the rest.
- On a Windows PC the tmux launcher runs through psmux: skein no longer refuses a tmux that reports a crashed pane as exited 0, as psmux v3.4.0 does. It starts the session, marks it, and reads how it ended as unread, never as 0, so the plan says `its process exited` with no code and a crash is never taken for an agent that finished. A status other than 0 is still believed. Where the machine has no `env` program, a default-home agent starts without `env -u CLAUDE_CONFIG_DIR`, and skein takes the variable out of the environment it runs tmux in. A tmux listing that leaves out an unlabelled session's empty fields is read as a session skein did not start. On a tmux that reports exit codes nothing changes. docs/wsl.md says what differs.
- On git 2.56, the check of whether a login reaches a repo (`ls-remote`) reads the whole git configuration of an account that keeps a commit or push check as a config hook, its url rewrites, ssh command and proxy among it, as it does for every other account; before, it read that account's credential helpers alone. No hook runs. A clone and a fetch of such an account, and every other git, are as before. skein takes go-gitrun v0.8.0 for it, which also starts fewer git processes for a second read of an unchanged clone on macOS and Linux.
- On Windows itself skein-engine now starts: its door is a named pipe, `\\.\pipe\engine.sock-<digits>`, where it was refused as "a Unix socket, which this system does not have". The pipe is made for your account and the system alone, a pipe already at the name is never joined, and a connection from another account is closed before a byte is read. A hook asks the pipe only once its owner reads as your account and the Engine's lock is held, where on Linux and macOS it judges the socket's folder and mode, which are unchanged. `skein setup --apply`, `skein up` and every command that reaches the Engine now work there. The approvals socket for a second approver is a pipe too, opened by you and the members of the group machine.toml names.
- On Windows a start no longer waits at Claude's trust dialog: skein writes and reads a folder's trust under the key Claude Code itself uses there, the path with forward slashes (`C:/Users/...`), where it wrote `C:\Users\...`, a key Claude does not read. The plan's line names that key. On Linux and macOS nothing changes.
- A note or a stand-down request now wakes an agent whichever way Claude spells the watched file: with `/` for `\`, a drive letter in another case, or through a link. skein asks the file system whether the two names are one file, where it compared the text and missed the wake on Windows.
- `skein job` on Windows makes a run's own temp folder in the temp folder Windows gives, where it used `\tmp` on whichever drive the command ran from. On every system the run now reads that folder as `TMPDIR`, `TMP` and `TEMP`, so a program that reads `TEMP` alone no longer writes where no run's end cleans up; each is put back when the run ends. On Linux and macOS the folder is still under `/tmp`.
- `skein doctor` on Windows no longer reports `host fault: the user lookup fails (The security ID structure is invalid.)` on a healthy machine. It asked for user -1, since Windows numbers no users; it now asks for your own account by the id Windows keeps for it.
- On Windows the `gh` shim that counts an agent's calls is now a file Windows runs, `gh.exe`, a link to skein where your account may make one and otherwise a second name of skein's own file, marked `.gh.exe.skein` with the file's checksum, so a `gh.exe` of your own put there later is never removed. Its folder is put on the PATH of Claude's Bash tool as Git Bash names it, `/c/Users/...`, where `C:\Users\...` was split at its colon and found nothing. On Linux and macOS nothing changes.
- `skein open` prints a line the shell you ran it from can run. In PowerShell and `cmd` it is `tmux attach-session -t =acme_hub`, where the POSIX quotes of `'=acme_hub'` reached tmux as part of the name; in Git Bash it is the POSIX line. Where the command needs a variable and the shell has no `env`, the line says which to set, in words. PowerShell 7 (`pwsh`) on Linux and macOS gets the PowerShell line too, where it got the POSIX one. In a POSIX shell on Linux and macOS the line is as it was.
- On Windows `skein rename` now moves the agent's worktree: git was started inside the folder it was asked to move, which Windows moves for no running program, and the rename failed with "failed to move … Permission denied". git now runs in the repository's main clone on every system, or in its git folder where that is a bare repository or kept elsewhere; on Linux and macOS a rename does what it did.
- On Windows an export of a fleet's database is now written: every export was refused with "walk exports/<name>/data: it is not a clean name inside the root". The folder and its files are named as before, `exports/<name>/data/<table>.parquet`, `manifest.json` and `sum.json`, and `sum.json` lists the files with a `/` on every system, so an export written on one system still checks on another and an export already on disk reads as it did. A backup's name was never refused and is unchanged.
- On Windows a transcript that is gone is now marked gone in the record when its folder is next walked. The walk's folder and the stored path are compared as the system writes a path, where a path written with `/` was never found under a folder written with `\`. On Linux and macOS nothing changes.
- The page shows the folder of a session outside the fleet as `~/repos/tidy` on every system. On Windows it read `~/repos\tidy`.
- The disk guard, asked about a folder under a path that is a file, now says `not a directory` on Windows as it does on Linux and macOS. It asked the free space of the file there, and said what Windows answers for one.
- machine.toml's refusal of a `[clones]` folder or a `[backup]` `to` that is neither absolute nor from `~/` now says `is not a folder's absolute path or one from ~/`. It said `from / or ~/`, which is not what an absolute path starts with on Windows.
- On Windows an Engine whose program is replaced by an upgrade now says it `was replaced`. It said `was written again`: which file a program started from was read at its first check, after the new one was in place. On Linux and macOS nothing changes.
- On Windows a fleet's agent sessions now outlive the worker and `skein down`. The Engine runs each fleet's worker in a go-proc job object that ends everything in it when the worker's call ends, and a session's psmux server was in that job, so every agent died when the worker ended and on down. With go-proc v0.42.0's breakaway the Engine and the worker let their children leave the job, and the launcher starts the session host outside it, at the system's ordinary priority: the psmux server that owns every pane sits outside the worker's job and runs on. Stopping the Engine stays a graceful signal, never an end of its tree. Where the shell itself runs in a job that lets nothing leave it, `skein engine start` and a tmux `new-session` now fail with an error instead of starting inside that job; the Engine's says to use a new terminal window. Off Windows nothing changes: breakaway is a no-op there and the tmux server daemonises itself.
- On Windows `gh` is now handed `APPDATA`, where it keeps its login (`%APPDATA%\GitHub CLI`): without it the Engine's worker's `gh` ran logged out and could not publish a pull request or a comment. On Linux and macOS, where the login lives elsewhere and `APPDATA` is unset, nothing changes.
- An agent no longer inherits the Engine's own markers `SKEIN_ENGINE_FLEET` and `SKEIN_WATCH_UNIT` from the worker that starts it: the launcher strips both from every session it starts, so `skein log now` and `skein start` in an agent's pane act as the agent's and never as the worker's. On a Windows PC, where psmux hands a session its caller's environment, the launcher takes the two out of the environment it runs tmux in; elsewhere the session's command drops them through `env -u`.
- The warning that an agent is near its context limit goes out only for a running session. An agent you stopped, parked, or that has exited no longer has its lead woken for a count that will not move.
- A lead is told of a context climb once: a round that reads an agent's context and not the replies that date the climb no longer ends it.
- On Windows, skein reads Claude's session records again. An agent no longer shows as waiting at a dialog with no session while it works or sits idle, and `park` takes an idle one. A wait read from an agent's pane is told to its lead once, not again after each of the session's notices.
- A read of an agent's binding no longer waits two seconds while the Engine is busy and a hook event waits to be taken in, so `status` is not held by it.
- A check that needs no model turn: a [[probe]] in machine.toml is a command the Engine runs on a timer. It tells its agent once when the command fails, and nothing while it passes.
- An idle agent is asked to stand down when it reaches its `idle_timeout`, instead of at the first round after it, which could be a safety round later, or never with `safety_round` off.
- `skein report`, `usage`, `job history` and `export --apply` start a stopped Engine when a person types them, and say so in one line on stderr; an agent's say the past is unread and end not ready (exit 4). Where the Engine can't be started, `report` and `usage` say so and print the rest, exit 0. A command that starts the Engine says how long it took, `skein engine start` counts the fleets it resumed, `skein status` says nothing of a stopped Engine while nothing needs it, `skein doctor` names it, and every line that says how to start it is `skein engine start`.
- skein's Engine sleeps while nothing happens: it no longer reads every fleet's timers, the events its hooks kept unsent and its own program's file every 2 s, nor an agent's inbox each second while a send waits. Each now wakes on the timer, the note or the file itself, and the files are looked at once a minute too, for a notice that was lost. After an upgrade it ends once the new files have not moved for 2 s, so an install still writing them is waited out.
- `skein doctor` names each skein-engine that runs and is not your own, with its process number and path, as one a test left behind is; where the running programs cannot be listed it says so.
- When one agent's turn or session ends, skein now reads that agent alone and not the whole fleet, so an event costs the same in a fleet of thirty as in one of three. An agent the plan would start, stop or park is always read first.
- A value of the wrong kind in skein.toml is told in plain words, "cap: a string given for an integer", and every such value in the file is told at once, where only the first one was.
- A worker of skein's Engine now ends when the Engine is killed or crashes, on Linux and macOS as it already did on Windows, instead of staying behind with its memory and its database open.
- An agent that crashes or is killed is now seen as it ends, by the system's own notice, and not at the next safety round. Its place under the cap is free at once.
- A working agent that goes unheard for 2 minutes is read once, so a session that died without a word, or a stop its fleet's worker missed, shows without waiting for a round of the whole fleet. machine.toml's `[engine] silence_read` sets the time, and `"off"` turns it off.
- The morning report no longer counts part of an agent's processes as its whole memory: where one of them could not be read, that sample's memory is unread. Each sample also records resident memory and CPU time.
- An agent whose session crashes or is killed is kept as stopped at once, by the system's own notice that its process ended, where it read as running until the next round. An agent whose process number is not known, as in a session on another machine, is still seen by the round.
- An agent idle at its prompt no longer wakes every two seconds to look for a note: it waits on the Engine, which wakes it when one comes.
- `skein engine` counts the events the Engine was never told of. Every 6 hours while a session lives, each fleet's worker holds what the events said of its agents against Claude's own session list, and a difference that still stands a minute later is one event missed, by its kind, with a line in the ledger. machine.toml's `[engine] audit_read` sets the time, and `"off"` turns it off.
- On a quiet fleet, a `skein status` that finds the Engine's reading stale now has the fleet's worker build the next one, so a second `status` within 15 s is answered from it instead of reading the fleet live again.
- `skein status` starts no git for a clone in which nothing moved. It asked each clone's refs, hooks folder and config again every time, over a second on a fleet of 35 clones; what the last command read is now kept in skein's cache folder until one of the clone's git files changes. A roster's clone that is behind its origin is still read each time.
- A command that starts the Engine says so at once where the Engine's program ends before it answers, with the file its output is in, and no longer waits 30 seconds for it.
- On Windows, a session closed while idle no longer leaves a wait behind that could take its agent's next note and show it to no one. The note stays held for the agent's next session.
- The Engine stops by itself once nothing has needed it for five minutes: no live session, no start that waits, no fallen agent to start again, no timer, no probe, no open command and no work of its own. The next command that needs it starts it. `rest_after` under `[engine]` in machine.toml sets the time, and with the login unit installed (`skein up --apply --watch` on a Mac) the Engine stays up. `skein engine` and `skein status` say whether start at login is on and why the Engine is up or down, and a tool call refused after such a stop says the Engine stopped by itself, with the reason `engine_rested`.
- A command on a fleet you never handed to the Engine is no longer refused because an earlier one came from another shell or another copy of `skein.toml`. Every fleet has one worker: `skein up --apply --watch` from the same shell keeps the one it has, and it makes rounds only while the Engine keeps the fleet. After you update skein, restart the Engine with `skein engine stop --apply` and `skein engine start --apply`: under an Engine from before this version a new worker answers commands but makes no rounds.
- A note no longer makes skein forget how an agent's last run went. Once an agent had been sent any note, or one was left held, dropped or held by a focus, a reboot that took it down was not read as a crash, so it was not restarted; `restart_after` counted from no start; and an agent already closed could be closed again every round.
- `skein send` costs less on a busy fleet: a send plans from what the Engine's worker last read, where its own note used to make it read the whole fleet again, and it asks the Engine for the ledger once, not five times. `SKEIN_STATUS_TRACE=1` now prints a line for each read of the ledger.
- The ledger names the agent that ran `skein team` or `skein remove` for the start or the stand-down it asked for. With the Engine keeping the fleet, it named the operator.
- Tool calls can be asked over http, off unless you turn it on: with `http_hook` set to a port under `[engine]` in machine.toml, Claude Code asks the Engine itself and starts no program for each tool call, about 10 ms less a call on the Windows PC it was measured on. A tool call made while no Engine answers is then always refused, and it is not for a machine shared with accounts you do not trust. `skein engine` and `skein doctor` say how it stands.
- A `skein send` without `--apply` no longer writes to the ledger. Where the agent would not be woken, the dry run left a `note left held` line for a note nobody had posted.
- In a fleet's worker log, each command the Engine applies begins and ends with a line that names the fleet, the command, who asked for it and how it ended.
- An agent's `skein park` of an agent you focused on is refused where the Engine applies it too. A focus that began after the command was checked and before the Engine applied it did not hold the park.
- A tool call or a `skein send` made while the Engine is restarted on purpose waits for it, up to 10 s, and goes through once it is back. `skein engine restart` and an install's swap now leave a mark that the Engine is coming back, good for two minutes; before, the moment between the two Engines read as stopped, and an agent that called a tool in it was refused with "retry: no" and stopped work. One still away after the wait is refused as `engine_restarting`, safe to try again. An Engine stopped on purpose is refused as before.
- A long ledger reads whole again: once the lines and their payloads together passed the database's memory bound, every whole read was refused with "at its memory bound", and the lines are now read a thousand at a time.
- skein's Engine no longer reads its list of fleets every 2 s: a fleet you hand it, take back or send a first command to has its worker started or ended at once, and an Engine at rest does less. The list is still read once a minute, so a listed fleet whose `skein.toml` was missing is taken up within a minute of the file coming back.
- A budget warning, a machine probe's failure or a missed event no longer makes skein forget how an agent's last run went. After such a line, a reboot that took the agent down was not read as a crash, so it was not restarted, and a closed agent could be closed again every round. After a note or such a line, an agent whose session had already ended before the reboot is told from one the reboot took down, and only the second is restarted as a crash.
- Doctor's count of the last hour's ledger lines, a start's hook notices and the report's past-limit starts ask the Engine for those lines alone instead of the whole ledger, so much less is sent and read as a fleet's history grows. Restart skein-engine after updating.
- The push gate now reads a folder and a program as Git Bash names them on Windows: `/c/repo` and `C:/repo` are the whole folder, and `git.exe` is git. It took such a folder as one below the session's own, so a push of a roster that does not load went through, and a rule for `git push` did not hold `git.exe push`. A push from a folder only Git Bash knows, such as `/tmp/repo`, is refused there, and the refusal says how to name the folder. A deny rule or a job's rule holds a program written with `.exe` or without.
- `skein report` and `skein doctor` no longer have the Engine send the fleet's whole ledger to say each agent's state: like a send, they start from what the Engine's worker already read and ask only for the lines since. So does `skein status` where the Engine has no reading of the fleet ready.
- `skein stop`, `park`, `plan` and `doctor` ask the Engine for the fleet's ledger once each time they read the fleet, where they asked four times, as `skein send` already did.
- Fix: the push gate judges each gated command in the folder it runs in. Since v0.4.0 it judged the session's own folder, so in a phase that holds a repo, `git -C <held repo> push` or `cd <held repo> && git push` went through from a session that sat in an allowed one, a push of an allowed repo was refused from a held one, and `land_requires = "verdict"` read the wrong clone. Every gated command of a line is judged now, not only the first. A folder skein can't read, such as `cd $DIR` or `git -C ~/repo`, is refused where the phase limits repos or a landing needs a verdict: write its whole path. After a `cd` that may have failed (`cd x; git push`) the session's folder is judged as well.
- `skein prune`, the Engine's own prune, `skein remove` and the archive of a Superset workspace now keep an agent's files while a session runs in its folder written in another letter case (`c:\` for `C:\`), and say which session. They took it for no agent's and deleted old scratch, the state folder of an agent the roster no longer names, or a worktree with the files git ignores in it. A known limit stays: a session started by hand in an agent's folder is known to `skein start` only by the folder's exact spelling, so a start may launch a second one beside it. The full match comes in v0.5.1. So does a session in a folder below the agent's, which none of these see yet, on any system.
- skein-engine no longer stays stuck when a database will not close. As it stops, it gives the closes 4 s, says which database did not close, closes the others, and ends; what was committed is read at the next open. A restore of such a database fails and says so, and replaces nothing.
- Fix: on Windows the memory and CPU shown for an agent or a job could count another program's process. Windows keeps the pid of a parent that ended and gives it out again, so a stranger could be read as one of theirs.
- A message skein-engine holds for an agent now leaves its lines in the run ledger, which were lost with nothing said, and an agent you have focused on has its messages held. skein-engine refuses to start, naming it, where its ledger or events are not wired.
## v0.4.15 (22 December 2026)

A release of fixes: a tool call waits out the Engine's restart, an agent and its lead are told of a climb toward the context limit once, and a fleet let go stays let go. v0.4.14 was tagged and never published, so its changes come with this version too: they are listed under v0.4.14 in CHANGELOG.md. skein and skein-engine speak door 38 in this release: install both together, since a pair of different releases refuse each other.

- A tool call that meets skein's Engine mid-restart, as every install's swap is, waits up to 10 s for it to answer instead of being refused at once as `engine_down`; one it still doesn't answer is refused as `engine_restarting`, saying to try again, and only a stopped Engine asks for a person.
- The Engine's worker keeps less of the last day of a fleet's events between its rounds: each row keeps only the data keys the watch reads, so a busy fleet's worker holds a smaller heap, and what the watch tells is the same.
- A Bash, Monitor, PowerShell or AskUserQuestion call starts one hook process, not two: the plain PreToolUse entry now leaves those tools to their guard's entry, which records the step and runs the plain entry's guards first.
- An agent and its lead are told of one climb toward the context limit once. A round that could not read an agent's context no longer ends the warning it had sent, and a note whose sending could not be recorded is not put in the inbox a second time.
- A fleet the Engine has just let go is no longer owned again while its database closes, which could refuse the next command for that fleet.
- A store write that skein's Engine gives up on, as it does when it stops mid-write, no longer returns a value its writer is still setting, and a database compaction stopped midway is waited for before what it holds is closed.
## v0.4.14 (16 December 2026)

A release about the machine and the Engine: a start that waits on the machine's cap, memory or disk starts as soon as room frees in any fleet, macOS's memory pressure is read before its floor, and status, a send and a round ask the Engine, git and Superset for much less. skein and skein-engine speak door 38 in this release: install both together, since a pair of different releases refuse each other.

- The Engine's budget run can be started on a hosted runner at any ref: `budget-run.yml` by hand (small or the epic's full sizes, against main or another ref) or by the label `ci:budget` on a pull request, and puts its tables for the ref and its base in the job summary and on the pull request.
- A start queued on the machine cap, memory or the disk starts within a second of an agent of another fleet on the same machine closing, parking or ending, and no longer waits for its fleet's next round. A fleet with nothing queued on the machine runs no round for another fleet's agents.
- One freed place on the machine, or one start's worth of memory, starts one waiting agent, whichever fleet it is in. Each start reads the machine cap and memory again just before it launches, one fleet at a time, and claims its place and its memory, which holds them while it launches and its memory for 2 minutes; no fleet waits for another's launch. A start that no longer fits is queued, not failed.
- The Engine now moves each agent's state, running, parked or stopped, on what it is told as it is told: a start, resume, adoption, park or close in the ledger, and a session's start or end in its hooks, beside the round's own reading. Each is ordered by its time, so a line or a hook's event that comes late or twice leaves the state as it would be had everything come once and in order.
- Status and a send no longer read the fleet's events table each time: the Engine keeps the last day of turn starts, guard decisions and forge calls in memory as they are written, and answers talk's focus, today's refusals and the forge's spend from there, and each session's last hook events too when a person's clock runs a few seconds behind the hook's. A read of a moment in the past still reads the rows.
- An agent's folder given as a relative path in skein.toml no longer matches a session by the folder of whichever process read it (the Engine's or the command's). Such a folder now matches no session by path, and a stop or status takes a session there as inside the project: a stop names it and never closes it, and status lists it. Write an agent's `dir` as an absolute path or from `~/`; a session skein started is still matched by its binding or the session id skein gave it.
- A send says whether its agent starts or waits from what the Engine already keeps of the fleet, without listing the launcher again, while no agent has started, parked or stopped since the Engine's last look, up to two minutes. Each start then lists the launcher again as it launches, and one that the cap, its team's share or its kind's max no longer fits is queued with a line saying so, rather than started.
- A restarted Engine worker keeps its first read of a fleet's last day of events as each page arrives, where it joined every page into one slice and split that by agent: that read allocates 57% less, and its first round about 12% less on a fleet of 48,000 events a day. What a round finds is the same.
- An idle fleet's round starts far fewer processes. The watch fetches its roster's clone once in five minutes, where it was once a minute, so a push to the roster is applied, and a roster behind its origin is named, within five minutes. A fetch that brought nothing no longer makes the round read the clone again with git, about a dozen git processes a round on a fleet with nothing moving. `skein engine --json` says, for each of a worker's last rounds, how many processes each step started and what they were (`git fetch`, `tmux list-sessions`, `claude agents`).
- A send, an up or a start reads the main clone only of the repos it starts an agent in, where it read every repo's clone (its default branch, its tree and whether its hooks are armed) to arm them again: the Engine's worker's rounds still do that. On a fleet of 35 repos a send made about 136 fewer git calls.
- On Superset, a send, an up or a status reads a stopped agent's ended terminal, and its exit code, from what skein keeps of the agent's workspace, where it asked Superset for that workspace's terminals each time: on a fleet with 19 stopped agents, a send asks Superset 19 times fewer, about 2.6 s.
- On Superset, a send, an up or a status lists the workspaces once, its project's and the machine's from one list, where it asked Superset for each: one call fewer, about 135 ms, each time.
- `skein check` tells a value of the wrong type in skein.toml by its key and the type it wants, as `cap: cannot decode TOML string into a value of type int`, and no longer names the Go struct field that holds it.
- A worker's memory limit no longer starts at a fixed 256 MiB: it holds none until its first collection has said what its heap is, then follows it (four times the live heap, at least 64 MiB), and a fleet whose heap is above 256 MiB is no longer held to it. `worker_profile` under `[engine]` in machine.toml names the folder each worker writes its allocation profile into (`SKEIN_WORKER_PROFILE` in the Engine's environment still wins), and `skein engine` shows the worker's memory limit, collector percent and profile folder with where each came from. A change takes effect at the Engine's next start.
- With SKEIN_STATUS_TRACE=1, a command's trace now has a line for every program skein starts (ssh, hatch, gh, a hook and the rest, beside tmux, Superset, git and claude), for each start guard it asks, and for each step of its plan, and ends with the command's whole time: what the lines above leave of it is work no line times.
- On macOS, the memory guard reads the pressure first: while macOS reports its pressure normal, a start goes ahead under machine.toml's `[memory] available` floor, which counts no inactive memory, and the plan says how much inactive memory stood beside what was available. Under warn or critical pressure, or where the pressure can't be read, the floor holds as before, and the refusal names the pressure. Linux, whose available figure already counts what it can take back, is unchanged.
- The context warning says "within its 30m warning at this rate" only while 30 minutes or less are left at the rate now, and reads that rate over ten minutes of replies at least, so a seat reading its brief at start-up, or a climb with hours left, is no longer warned of as minutes from its limit.
- On Superset 2, which lists a workspace's live terminals alone, a send, an up or a status reads a stopped agent's ended terminal from what skein keeps of its workspace, where it asked Superset for that workspace's terminals every time: on a fleet with 19 stopped agents, a send asks Superset 19 times fewer, about 2.9 s.
- `skein status`, read live, asks skein's Engine for its agents' bindings and held notes in one call each, not one or two calls an agent: about 24 calls on a fleet of 67, down from 151.
## v0.4.13 (16 December 2026)

A release about cost and time: the Engine answers a hook faster, a round and a served command ask the Engine and git for less, and a stall, a wait, a held note or a restart is acted on as its time passes, not at the next safety round. skein and skein-engine speak door 37 in this release: install both together, since a pair of different releases refuse each other.

- The Engine answers a hook faster: the statements that record a guard's decision and its line on the ledger are prepared once a connection and reused, not planned again on every tool call.
- The Engine reads the phase cache file once and keeps it until the file changes, not on every tool call of every agent.
- A round asks tmux for its sessions once, where it asked twice: the project's held sessions and the machine's count come of the one list. Superset is still asked twice, since its two lists differ.
- A round at rest starts fewer git processes: what decides a repo's hooks (its default branch, the hooks folder on it, where git runs hooks from) is read again only when the clone's refs or config, or your own git config, change, and an idle agent's folder is read once for each time it goes idle, not every round. A round's idle checks no longer read the whole config again.
- A start, wake or `up` that the Engine's worker serves no longer holds the fleet's turn while its worktree is made and its session launches: it holds the turn to decide and to write what it did, and lets it go in between. A round, or another command, no longer waits behind a slow launch (41 s of a 64 s round on a live fleet). The agent being launched counts as running against the cap, and a second start of it in the meantime is refused, saying its start is in flight.
- Status and a round read each agent's context from one index of the sessions the agents hold, and take the candidates the report already found, where each agent rebuilt the index and the candidates were found twice.
- `skein send`, `skein up` and `skein start` no longer ask skein-engine for the fleet's whole ledger in their own process: they take the place in it the Engine's worker kept with its last round and ask only for the lines past it. Each asked for the whole history once, or twice while its own replay of it ran, so a send or an up cost more with every day the fleet kept: about 6.5 times as much at three weeks as at one day.
- `SKEIN_STATUS_TRACE=1 skein status` prints a line on stderr for each git, claude, tmux, Superset and Engine read, with the time it took, so a slow status says where it waited.
- A start waiting on room no longer waits for the safety round when every idle agent it could park has been idle under 30 seconds: the fleet's worker runs its next round as the first of them reaches 30 seconds at its prompt, and its log names the start it is for.
- A fleet's worker no longer spends its cores in Go's collector on a large fleet. Its memory limit was a fixed 256 MiB, which a worker whose live heap was 70 to 200 MB ran against every round. The limit now follows the worker's live heap, four times what it keeps and never below 256 MiB. `worker_memory` under `[engine]` in machine.toml fixes it at a size such as `"1G"` or turns it `"off"`, and `worker_gc` sets the collector's GOGC percent. `GOMEMLIMIT` and `GOGC` in the Engine's environment still win.
- `skein status` no longer asks skein-engine for the fleet's whole ledger to say which agents are queued: it takes the place the Engine's worker kept with its reading and asks only for the lines past it. Its cost grew with every day the fleet kept, about 3.7 times as much at a week as at one day.
- Status reads each repo clone's hooks eight clones at once, where it read them one after another, so a roster of dozens of repos no longer waits on each clone in turn.
- A hook call answers faster. To find a fleet's roster, the Engine read its own socket's address from a file, made a request to itself and ran a database statement on every hook call. It now reads the registry of projects from memory, kept from the first read until a project is registered or forgotten.
- A stalled or silent agent is told as `stall_after` passes, not at the next safety round: the fleet's worker runs its rounds when something moves, and a stall is the absence of an event, so its next round now runs at the first agent's `stall_after`, and its log names the agent.
- A restart the sweep holds back for a time goes ahead at that time, not at the next safety round: an on-demand agent down with live work as `restart_after` passes since its last start, and an agent that went down after each of its last starts as its restart gap ends. The worker's log names the agent.
- The Engine lists a fleet's bindings in one query, where it read them one agent at a time, and the worker's watch round reads them in one list where it asked for each agent's alone: at 40 agents a send or an up costs the Engine less than half the calls into its database it did.
- The watch's other clocks are kept on time too, not left to the next safety round: a wait on a person reaches the operator as `wait_after` passes, a held note is told as `held_after` passes, and skein's continue reaches an agent as `turn_retry_gap` passes after a failed turn, or as `limit_resume_after` passes after its account's limit resets.
- A worker can say where its memory goes: with `SKEIN_WORKER_PROFILE=<folder>` set in the Engine's environment, each worker writes its allocation profile into the folder as a round ends, the last five kept, for `go tool pprof`. Unset, it writes nothing.
- A worker restarted with the Engine no longer reads every transcript from its first byte when the Engine's door has not yet answered: that round reads nothing and says so in one line, and the next goes on from where the record holds each file. A restart had cost each large fleet gigabytes a round for a quarter of an hour.
- A send, an up and each round of the Engine's worker read every agent's held notes in one call to the Engine, where they asked three or four times an agent: on a fleet of 40, a send costs the Engine less than half the calls into its database it did, and an up about a fifth.
- The Engine's worker holds its last day of a fleet's events once, split by agent, where it kept them twice: about 300 bytes an event less, some 15 MB on a fleet of 48,000 events a day. What its watch round finds is the same, and the morning report reads its events whole, as a command reads them once.
## v0.4.12 (16 December 2026)

A release about cost: the Engine's worker runs a round only when something it reads moves, and a round, a served command and a long transcript's first read each take less memory, fewer processes and less time. skein and skein-engine speak door 36 in this release: install both together, since a pair of different releases refuse each other.

- `skein status` shows, beside a worker's average cost, its worst round's wall time and CPU and the p90 of its rounds' wall times, so a burst the average hides shows. `--json` carries them as `worstMs`, `worstCpuMs` and `p90Ms`. A CPU time unread in any round says so and is never shown as 0.
- A fleet's database keeps the detail of what a session did for 30 days where `keep_days` is unset, where it kept 400; a session's totals, the other facts and the ledger are kept for good as before, and a roster or machine that wants more sets `keep_days`. The sweep now also deletes each large tool answer no remaining event or ledger line names: before, a swept event's answer stayed in the file for good, so neither `keep_days` nor the size limit made the file smaller. On a made-up fleet of 10 agents over 14 days, sweeping its older week took the compacted file to 18 MiB from 32 MiB.
- A push is no longer refused for a loaded machine: a member that runs over its time is not judged when the 1-minute load is above 0.7 of the CPUs (7.7 on 11), where it was above all of them, a load an 11-core machine with agents building beside the push seldom dropped under. A member over its limit on a quieter machine is red as before. The repo-checks member also takes `SKEIN_TEST_TIMEOUT` where `SKEIN_REPO_TIMEOUT` is unset, since the push hook passes on only the first, so a loaded machine can lengthen it.
- The Engine holds each fleet's database to 96 MiB of memory and one thread, where it was 256 MiB and two, and the machine's to one thread. `[store] memory`, `machine_memory` and `threads` in machine.toml set them. A first read of a fleet's whole ledger no longer holds every event's payload in memory: on a fleet of 220 MB it peaked at 224 MB, where it took 535 MB.
- A fleet's round that fails, such as one whose launcher can't list its sessions after a sign-in expired, no longer writes a `watch` line to the ledger or prints the same error every round: the worker says the reason once, and again only when it changes, and from the third failed round in a row tells the roster's top agents once, without closing any other notice. `skein status` says the fleet's rounds are failing, how many and since when, with the last reason, and `--json` carries it under `failing`; `skein engine --json` shows each failed round's reason. Door number 34.
- A command the Engine's worker serves, such as a park, a start or a stop, now reads only the fleet's ledger lines its rounds have not read, where it decoded the whole history again each time. `skein engine --json` lists each worker's last commands served beside its rounds, with what each asked of the ledger.
- A start refused or blocked for the same reason round after round writes its ledger line once, until the reason changes. It was written again every round of the Engine's worker.
- A fleet's worker and the Engine read its config files once and keep what they resolved until a file changes, where each round, each served command and each tool call read them all again. Instruction files (`skein.md`, `machine.md`, a kind's or an agent's card) count as config files: editing one is read at the next round.
- A push no longer goes red for the `os-files` member on a PC with endpoint scanning: its limit is 20 s, where it was 6. It measured 13 to 15 s at load 6 to 7.6 on an 11-core PC, a load under 0.7 of the CPUs (7.7), where an overrun is not forgiven.
  budget os-files: measured 13 to 15 s at load 6 to 7.6 on an 11-core PC with endpoint scanning (Sophos), under the 0.7 x CPUs load that forgives a member's overrun; 6 s blocked a push.
- A fleet's round in the Engine's worker no longer reads the fleet's run logs, which nothing in the round used: each round fetched the run logs' clone when it was stale, listed it and read every day's file of the last day again, about a second of git on a loaded machine and more when it fetched. The morning report still reads them.
- A fleet's worker runs a round when something it reads moves, as the Engine is told it: a ledger line the plan reads, a session's start, end, turn's end or wait, a change to any file the roster was read from (machine.toml and the kinds' files too, not only skein.toml), or memory freed while a start waits on it. An agent calling tools no longer starts a round, and memory is read only while a start waits on it. machine.toml's `[engine] safety_round` sets the round that runs anyway, or turns it off with `"off"`, and `skein engine` shows which applies.
- `skein status` says how many processes a worker's round started, beside what it allocated, and `skein engine --json` gives each round's `children`. A round starts fewer of them: skein keeps one git per process, so git's own answers are kept between reads, and it reads a roster clone's lag again only when one of its refs, its index or its last fetch has moved. The Engine's door is 35: a skein and a skein-engine of different releases refuse each other until both are the new one.
- The Engine keeps each session's latest hook events in memory as they are written, and answers status's and the round's read of them from there: about 40 microseconds where the query over a fleet's events took about 14 milliseconds. An event sent twice, or late from the unsent files, changes nothing it should not, and a read of a moment in the past still reads the rows.
- The first read of a long transcript costs a third of the memory it did: a 50 MB transcript that allocated over 6 GB to read now allocates about 2 GB, so a worker that takes in a fleet's history after an upgrade or a lost checkpoint no longer spends gigabytes and seconds on it every round. A transcript that only grew is read from where the last round stopped, as before.
- A database whose bound machine.toml leaves unset is held to twice its file's size as the Engine opens it, never under 96 MiB for a fleet's or 128 MiB for the machine's and never over 1 GiB, so a fleet with weeks of history no longer fills its bound. A statement refused for want of memory fails alone and names the bound and the `[store]` key that raises it, and `skein send` wakes the agent for its note even when counting what else is held for it fails.
## v0.4.11 (14 December 2026)

- `skein engine --json` shows what each worker's last 20 rounds cost: wall time, CPU time, what was allocated, the collector's CPU, the time of each step, and how often the round asked the Engine for the ledger and how many lines came back. It also shows what the Engine process has spent since it started, its calls into C among them. A CPU time this build does not read says so and is never shown as 0.
- The Engine's worker no longer looks at every transcript Claude keeps on each round. It lists them all every three minutes, and between those it looks only at the agents' folders, the live sessions and what was written in the last 15 minutes, so a round costs the same however much history a fleet has. A session that went quiet and is written again is read at the next full listing.
- Each round of the Engine's worker reads only the ledger lines written since the round before, where it walked every line again for each agent: what it asks of an agent's runs, holds and stand-downs is kept between rounds, so a fleet with a long history costs a round no more than a new one. A ledger restored from a backup is read again from its start once, beside the rounds.
- A round of the Engine's worker asks skein-engine for the fleet's ledger twice, once to read it and once in its turn, and every reader in the round (the marks, the ends, the crash and live marks, the status report, the start's dependencies) reads that one read, where each asked again: eight asks a round, thirteen where a command applied something meanwhile. When a command did, the plan is made again from the turn's read, asking nothing more.
- An `up` that the Engine's worker applies plans from the world the worker's last round read, as `start` and `send` do, with what the ledger answered that round, and asks the Engine only for the ledger lines written since: it no longer reads the fleet's whole ledger, nine times, before handing the worker its plan. Every command that reads the runtime's trust settings stops reading the ledger to do it.
- The Engine's prune runs beside a fleet's rounds, where it ran inside one: a round that finds it due starts it and goes on, so a cold prune no longer passes `round_limit` and has the watchdog end the worker. It stops at its own bound, `round_limit`, keeping what it walked, and its mark is written when it ends, so a prune stopped part way runs again at the next round. One fleet's worker prunes at a time for the machine. `skein status` says a prune that runs, and since when.
- Skein Web, the read-only page in the browser, is removed for now, with `skein view` and `skein engine web`: skein is a terminal program, and `skein status` and `skein tui` show the fleet. The Engine serves no page, and a build of skein needs Go alone, no Node. machine.toml's `view_addr` is still read, so a file that sets it loads, and does nothing.
- `skein send` to an agent it does not wake (a person's stop holds it down, it runs outside skein, a start waits for room, or the fleet's turn was busy past `[send] wait`) now writes a `note left held` line in the ledger with the reason, so a note that never arrived can be traced from `sent` to why it waits. The note stays in the inbox and the sender's refusal is unchanged.
- `skein status` says what the fleet's Engine worker spent on its last rounds, in one line beside the background work it runs: how many rounds over how long, their CPU as a share of a core, and a round's mean time, its three longest steps and its bytes allocated, for example `worker 14 rounds in 10m0s, 6% of a core; a round 210 ms (reading 120, feed 40, apply 30), 2.0 MB allocated`. `--json` carries the same under `cost`. A worker now names its fleet when it tells the Engine its memory, and `skein engine --json` shows it in the worker's row. Door number 33.
- The Engine's worker no longer keeps the fleet's whole ledger in memory between rounds: each round asks skein-engine only for the lines written since the round before, and only where the ledger stood is kept. Its memory stays the same as the ledger's history grows, so the collector no longer works through it.
- The Engine answers a round's ask for what is new in the ledger without reading any payload when nothing is new, and with one key lookup per line when a few lines are, where it joined the ledger to every kept payload on each ask. A longer read, such as a worker's first, still joins them in one pass. Erasing a payload looks for ledger lines that name it by the digest as the ledger keeps it, without converting each row's digest first.
- An `up --apply` the Engine's worker could not lift the stops for now says why: which agents it held down, whether reading or releasing the holds failed, and the error, where it said only "it ended failed". A Command that cannot open the fleet says why too. Opening the fleet for a Command no longer swaps the worker's error stream, which lost what its rounds said meanwhile.
- `skein engine --json` now shows the CPU time each of a worker's rounds took, and the Engine's own since it started, where both read unread before.
## v0.4.10 (14 December 2026)

- Each reader of a fleet's ledger in a round of the Engine's worker (the plan, the observed states, the capture and a served command) now shares the chain the worker holds, where each copied the whole chain. On a fleet whose database is 200 MB, about 45,000 ledger lines, a round's ledger reads allocate about 57 KB, where they allocated about 69 MB, so the worker spends far less of its CPU collecting garbage. The worker no longer keeps a second copy of the ledger's text.
## v0.4.9 (14 December 2026)

- The Engine's prune keeps what each agent's scratch and tmp folder weighed, in skein's state, and walks a folder again only where its own entry changed or the weight is a week old, keeping them as it goes so a prune ended part way loses none, where it walked every folder of every project whole at each prune. A folder the kept weights say may go is walked fresh before it is deleted, so a file written deep in it since is never lost. The worker's log says why each prune runs, how many folders it walked and how long it took. A scratch or tmp item that could not be walked is now kept, saying so, where it could be deleted beside one that went.
## v0.4.8 (14 December 2026)

- skein keeps machine.toml once it has read and checked it, and reads it again only when the file or its folder changes, so the commands the Engine's worker serves no longer read and check it each time. A folder another account can write is still refused at once.
- After skein types `/remote-control <project · agent>` into a session, it reads the pane, and where Claude Code's Remote Control panel ("Disconnect this session", "Show QR code", "Continue") is open it presses Enter, which takes Continue, and reads the pane again until the panel is gone. It never selects Disconnect. A panel that stays open is logged as failed, naming it, and the relink is not typed again. tmux, the ssh launcher and the fake read a pane; a launcher that cannot leaves the panel to a person.
- The relinked line a Remote Control relink writes was refused by the ledger, so no round ever read it back and skein typed `/remote-control` into each idle session every round. It is recorded now, so a switch of account is relinked once per run. `[accounts] relink = false` in `machine.toml` turns the relink off; unset is on.
## v0.4.7 (14 December 2026)

- `skein park` takes `--wait`, as `stop` does: it bounds the wait for the fleet's turn, the read of what runs and the Engine's answer, and reaches the worker that closes the agent, so on a loaded machine a park is no longer refused after a fixed 20 s. A park the Engine took and has not answered says its worker goes on and parks the agent once it is idle at its prompt.
- skein-engine no longer calls a fleet's worker gone while it is applying a Command it took: a worker asks for the next Command only after it answered this one, which at the machine's cap takes minutes, and a command sent meanwhile was refused as "no worker has asked since 1m15s".
- The Engine's workers no longer run `hatch hook armed` on every round. Whether a repo's main clone is armed is read once per commit of origin's default branch and kept until the branch moves or skein arms the clone, so a round runs hatch only after a fetch moved the branch. Where the clone pins hatch, each of those reads built hatch through `go tool`, so a fleet with every agent stopped spent about a fifth of a core on it. A hatch that refuses, and an arm that fails, are kept the same way: the round says so and does not ask again until the branch moves. A missing hatch is still asked about each round, so installing it takes effect at once. Where git runs a clone's hooks from is still read each round, and `skein doctor` still asks hatch every time.
- The Engine's workers no longer run `git status` in every down on-demand agent's folder on every round. What a folder holds unsaved is read once after the agent's last run and kept for up to 5 minutes, since no session changes the folder while the agent is down. A change made by hand is read within those 5 minutes, and a folder that could not be read is read again the next round. On a fleet of 22 held agents, one round took 149 ms in place of 1.2 s, with less than half the memory churn.
- With Superset as the launcher, the Engine's worker now reads one `superset snapshot` a round for every session's state, where it read one for each launcher it made, and asks a session's workspace for its terminal list only once, when it first finds that session ended, to read its exit code. A round of 17 agents, 7 of them ended, starts 3 Superset processes where it started 11.
- The Engine's worker's 2-second ledger poll now reads only the ledger lines written since its last poll, where it copied the whole ledger each time: a minute of polls over a ledger of 10,000 lines allocates 7 MB, where it allocated 245 MB, so the worker spends far less of its CPU collecting garbage.
- With `[accounts] approve_moves = true` in `machine.toml`, an account switch on the machine no longer holds running sessions at "This session belongs to another account". Before a start, skein approves in the config home's `.claude.json` each move between the accounts that home has known, the same choice as the dialog's "Continue, and don't ask again". It is off unless you set it, because it lets a session's history be shared across your accounts. The plan says so first (or, with it off, that the dialog may appear), and the start's ledger line says how many moves it approved. A failed approval is said and never refuses a start.
- The Engine's worker keeps a fleet's config (the roster, its kinds' and agents' files and machine.toml) between the commands it serves, `skein log now`, `send` and `status` among them, and reads it again only once one of those files changes or one is added or removed: a command no longer parses and checks the whole roster. 100 NOW lines at 17 agents allocate 2.6 MB where they allocated 268 MB.
- A roster clone that several projects share now keeps up with its origin. Each project's roster sits in its own folder of the clone and names the clone's repo for its phase or run logs. The round used to refuse to fast-forward such a clone as soon as one agent worked in its repo, even from a worktree of its own, so roster changes stayed off until a person pulled the clone. The round now fast-forwards the clone when the roster names its repo for its `[phase]` or `[runs]`. It still refuses a clone that holds an agent's folder, and a project's own clone that the roster does not name.
- `skein status`, `check` and `doctor` now say why the round leaves a roster clone behind, in the round's own words. Before, they said the next round would fast-forward a clone the round in fact refused. A roster in a sub-folder of such a shared clone now reports the clone's lag too; before, it said nothing.
- If the round leaves a roster clone behind its origin for the same reason three rounds in a row, the roster's top agents now get one note about it. The note names the clone, the reason (for example an untracked file where a pushed commit adds the same path), the files in the way, and the `git merge --ff-only` line that applies the commits once the way is clear. Each reason is told once; a new reason is told again, and the count ends when the round moves the clone. Before, the only sign was a line in `skein status`, and a fast-forward could keep failing for hours.
- After an account switch on the machine, skein links each agent that runs with Remote Control to it again: once it is idle at its prompt, the round types `/remote-control <project · agent>` into it, the same name its start gave, so the phone keeps listing it under one name. The ledger's `relinked` line names the account, and it is typed once a switch. Where the launcher cannot type into a session, the ledger says Remote Control is lost until the agent's next start.
- The Engine's worker now reads a fleet's day of events without copying it each round, and judges each agent on its own events, split once and kept between rounds, where it scanned every agent's events once for each agent. At 100,000 events and 17 agents, a round's event read and assessment allocate about 4 MB, where they allocated about 216 MB, so a big fleet's worker spends far less of its CPU collecting garbage.
## v0.4.4 (13 December 2026)

- A start on a machine near its limit now waits up to 15 seconds, not 5, to read which processes run `claude` as it launches, so a loaded machine no longer refuses it at 5 seconds. Past 15 seconds it still starts nothing, and it says the command lines took longer than 15s to read, where it said "context deadline exceeded"; the ledger keeps how long it waited. The read itself now ends at those 15 seconds, so a stalled process no longer leaves a read running behind each start.
- A command handed to the Engine's worker gets its answer when that worker ends. A worker told to end (`skein down`, an Engine stop, an `up` with a new environment) finishes the command it holds and answers it first. A worker that dies mid-way has the command answered at once, as not ready and maybe partly applied, so nobody waits out the command's bound for it.
- On a busy machine, a write of what the agents' transcripts say to the Engine's record waits as long as any other write does, up to 30 seconds. It no longer stops at 3 seconds and sends the same notes again 30 seconds later. The worker's pass over the transcripts still stops waiting at its own bound (`[sweep] feed_for`, 5 seconds by default).
- skein no longer reads CI runs. The Engine's workers stop reading every repo's open pull requests every few minutes, so the note "CI run ended" is gone. `skein wait` is removed too. The check that tells a lead about a quiet agent reads only the agent's folder now, so being idle on an open pull request with everything pushed is no longer reported. The Engine also stops asking GitHub, every round, whether each idle or crashed agent's ticket is still open. An idle agent is now stood down, and a crashed on-demand agent restarted, by what its folder holds unsaved alone; a stand-down is still refused while work is unsaved. Each read was a large GitHub query: on one machine, four fleets' reads spent about 40% of the shared login's hourly GitHub budget and tripped GitHub's secondary limits, so agents' own `gh` calls were refused. An agent that needs a run's result reads it with `gh` itself.
## v0.4.3 (13 December 2026)

Proven with Claude Code 2.1.340.

This is the first public release since v0.4.0. v0.4.1 and v0.4.2 were tagged but never published, so this release carries all three, and the notes below cover everything since v0.4.0.

### Engine CPU and stability

- The Engine answers commands and hooks while it takes in a long history. History goes in short jobs behind every request, so a request waits tens of milliseconds at most, where `send`, `stop` and `start` used to time out after 30 seconds.
- A put of history that got no answer waits 30 seconds before it is sent again, so a busy Engine is not handed the same history every round.
- The Engine reads each agent's context rise only from what its transcript gained since the last round, so a round over a fleet with high contexts takes tens of milliseconds instead of seconds.
- The Engine reads the contexts of a fleet of any size. A fleet of about forty agents or more used to leave them unread every round, so `skein status` read that fleet live.
- A worker round reads only the newer events of the last 24 hours, not the whole window again. Its asks for each agent's held notes, binding and config come once a round, not several times.
- Each database is held to two threads and a memory budget: 128 MiB for the machine's database and 256 MiB for each fleet's. Workers send facts in smaller pieces and hold their Go memory to 256 MB.
- Each fleet's database closes after ten idle minutes and opens again at the next hook, command or round, so an unused fleet gives its memory back.
- A database has a size limit beside its age limit: `max_size` under `[store]` in machine.toml for each fleet, 256M when unset, and `machine_max_size` for the machine's, 512M when unset. Past it, the sweep deletes the oldest rows first.
- A successful outside call is kept 2 days in the record and a failed one 30, then each day is rolled up into one row a kind. `edge_ok_days` and `edge_failed_days` set these.
- A database file shrinks after its sweep deletes rows. Once a quarter of the file is free, a fresh copy replaces it, and a file past its size limit is compacted at the next sweep even when what it holds is under the limit.
- The machine's database counts each quick outside call in memory and writes one sum row a minute for each kind. Errors, refusals and slow calls are still one event each.
- skein-engine writes each event as one statement and prepares its most-run statements once per connection. A command's calls to the Engine share one connection to its socket.
- The Engine's worker writes each fleet's NOW lines once a minute, as one commit. The Engine's watch round asks for an instance's lead only when it needs one.
- An idle worker's end is said once as "on call ended" and no longer counted as a failure, so a few quiet commands no longer hold the worker away.
- A reload of the Engine that meets launchd while the old one is still going away is retried up to five times over about 15 seconds.
- `skein up --apply --watch` for a fleet the running Engine does not keep no longer unloads and reloads the Engine every fleet shares. It says the unit differs and that `skein engine restart` loads the new one.
- A restored fleet's changes reach the page at once, and a fleet let go closes its database without holding up the other fleets.
- The Engine's service is scheduled as interactive, so a machine busy with builds no longer throttles it below them.
- `skein usage` reads a busy week in under 32 MiB, where it took 128 to 256 MiB, and reads only what its answer needs.
- `skein send`, `park` and the Engine's worker read one `superset snapshot` for the sessions it shows running, and list a workspace only for one it does not, one list at a time.
- `skein job history`, the morning report and an agent's held notes read whole, however long. Each came from the Engine in one answer that skein reads at most 1 MiB of, and a busy night's report or an inbox of several hundred notes ended with "unexpected EOF". Each now comes a page at a time.
- A `skein log now` no longer reads as the start of a seat. The Engine's worker took the line's writer for its own round's, so a start the round made was told to the agent that wrote the line.
- The Engine's stop no longer starts a fleet's worker once more as it ends.
- `skein doctor --edges` counts each outside call once while a day of them is rolled up, and a rolled-up day says when its last call was.

### Jobs

- A job in machine.toml takes `cores`, which a run reads as `SKEIN_CORES` and nothing more: skein no longer sets GOMAXPROCS or Go's `-p` itself. A job's `env` table sets them, for example `env = { GOMAXPROCS = "${SKEIN_CORES}", GOFLAGS = "${GOFLAGS} -p=${SKEIN_CORES}" }`. `skein check` warns where the slots' cores add up to more than the machine's cores less 2. Add the `env` line to a job after you upgrade, since an older skein refuses it.
- Every session and every job run carries `SKEIN_CORES`, so a test runner, a browser suite or a gate can size its own workers to the cores it may use.
- `lint` and `build` can be jobs of their own in machine.toml, each taking a slot at its own `cores`. Without them nothing changes.
- `quick_packages` on a job lets a few named packages' tests start beside a held slot. Whole-tree runs, `-race`, `-fuzz` and `-bench` still queue.
- A job run's TMPDIR is now `/tmp/skj-<random>`, a short path. Node gates failed in a slot before, because a socket path in the longer folder passed macOS's limit.
- A run the Engine did not answer for is kept in a file and sent again at the next take or release, so a busy Engine no longer drops runs from the job history.
- `skein job history` shows each run's CPU time and peak memory beside the load and memory pressure at its end, and marks a run that failed at a mean load above the machine's cores as `load-suspect`. The agent and its lead are told once to rerun it alone before diagnosing. A holder whose run has used no CPU time for its job's `stall_after` (30 minutes) shows as stalled, and its lead is told.
- A job may declare `[jobs.NAME.proves]`, and `skein proven TREE --tier TIER` then asks this machine's job history for a green run that proved the tier on that tree, so a repo's own hook can skip a tier already run.
- `skein warm` runs a worktree's setup step under its job and records it; `--again` runs it whether due or not.
- A repo can declare its setup step in `skein.toml` (`[repos."owner/name".setup]`): the command, the job whose slot it takes, when it runs (`create` in a worktree it has not run in, `change` when files it names change) and the environment it is given. `skein warm` says whether it is due and why. A failed run is due again: the agent and its lead are told, and the agent's next start is held as `setup failed` until a person runs `skein warm --apply` and it ends 0. With `create`, the start that makes a worktree runs the step beside the session in a tmux window of its own. Every session also carries `SKEIN_CACHE_DIR`, a folder of its own that no install clears, for a linter's or a compiler's cache.
- `skein job <name> --shell -- <command>` runs a command through your shell, so your shell functions and aliases apply. `shell = true` on a job does it for every run, at about a second's cost each.

### Hooks and clones

- A tool call no longer waits out a slow Engine. The hook waits for the Engine until half a second before its limit, then answers from local files and records that it went ahead without the Engine.
- A push past the gate and a question to a person still wait for the Engine's answer, and a stopped Engine still refuses every tool call.
- A refused tool call names its reason, one of `engine_down`, `engine_slow`, `door_mismatch`, `engine_unread`, `event_unread` or `not_set_up`, on a line a script can read.
- `skein doctor` says how many tool calls in the last hour went ahead without the Engine's answer, and how many were refused for want of it.
- In an unattended phase, a permission prompt is refused before it shows, the agent is told which call nobody can approve, and the refusal is recorded. An attended phase shows the prompt as before.
- A person's command typed in an agent's session is refused with the reason and what to do, and a person runs it from a terminal outside any agent session.
- When the hook refuses a command of several lines, say a heredoc written before a bare `go test`, it names the one part that needs a job and shows it as it runs under `skein job`, and says every other line stays as written.
- The push gate refuses a push it could not place, naming what it could not read, where it let the push through as another repo's: a repo that could not be read in time, a roster repo's default branch or push words it could not read, or a registry of projects that could not be read.
- A message from a person or another agent reaches a session that is working as plain context at its stop, not as a "Stop hook blocking error". A stand-down and skein's own notes still block.
- A branch's pre-push runs the repo's whole-tree checks only when a push changes the build, gate, hook, workflow or tool-pin files. A push of Go code, docs or change files alone stays within seconds.
- The pre-push hook asks GitHub whether the repo's test workflow passed on a `v*` tag's tree, and skips the full tier when it did. `skein proven --hosted owner/name <tree>` asks by hand. A forge it cannot read is no proof.
- A fleet clone whose repo flipped to `core.bare = true` is named in `status` and `skein doctor`, with the `git config core.bare false` that repairs it. Each round sets it back itself.
- A clone whose `core.hooksPath` moved off the armed hooks is armed back under `--apply`. `skein doctor` names each repo whose default branch has no hooks folder, so its pushes run no pre-push.

### Send and notes

- `skein send` and `skein start` plan from the Engine's reading of the fleet a moment before, and say how old it is. A reading older than 15 seconds, or one made before a start, stop or park, is not used.
- `skein send` to another project's agent names the form that works: `skein send --project <project> <agent> "<text>" --apply`.
- `skein send --apply` ends by saying whether the note was delivered or is waiting in the receiver's inbox unread. `skein status` shows how many notes wait unread for each agent.
- `skein send` waits for an agent to take its note on one call the Engine holds open, not a question every 100 ms. Against an Engine that does not hold the call, it asks every 100 ms as before.
- `skein send` reads the inbox of the seat it sends to, and no other seat's.
- A note sent from an agent with the command meets the same limit SendMessage meets. Past `message_max` notes to one agent in the window, the note waits in its inbox and wakes nothing. At `message_ceiling` it is refused. A person's sends are not counted.
- A note refused for its length says its length in bytes, the unit the limit of 1000 counts.

### Status

- `skein report --check` names each agent still stuck at the end of the night, where it said only how many. It judges a night from skein's own records: 0 when nothing stands open, 1 when something does, 4 when something could not be read.
- `skein report` reads each session's messages from the transcript its record holds, and shows RAM per role, since the Engine records each running agent's memory every five minutes.
- The report gains Dialogs and Notes held sections, and `[report]` takes `note_held_after` and `night_min`.
- `skein status` answers from the Engine's reading while it is under 15 seconds old, and says its age on the first line. `status --json` carries it as `reading`. When the reading is old because the Engine's rounds could not build another, status says why.
- `skein status` no longer walks every agent's scratch and tmp folders. The Engine weighs them at its start and every 10 minutes after, and status says until the first weigh that they are not read, never 0 B.
- `skein status --json` says how far the fleet's history is taken into the record, under `intake`.
- An agent whose turn ended while Claude's background tasks still run reads `working`, not `idle`, and idle time runs from its last turn's end.
- A wait at a permission prompt names the call it asks for, such as `Bash: git add -A`, in `skein status` and in what the agent's lead is told.
- An agent whose context stands past its warning's share for more than 16 MB of transcript is warned, and its lead is told, once for that climb.
- An agent burning its context fast is warned while it still has time to hand its work on: 30 minutes before its limit at the rate it climbs, or at its share (80% by default), whichever is first, and the warning says the minutes left.
- A round whose read of a fleet's events does not come back says the events were unread. It no longer tells every lead that its seats' hooks stopped firing.
- `skein engine` prints the Engine's state in plain words: since when it runs, how fast it answers, which fleets it keeps, and the hook's p99. Anything it could not read says unread. `--json` gives the same fields.
- `skein engine` also shows what each database takes in memory and on disk, the Engine's own Go memory, each process's footprint, and the calls by route. The Engine's door says when it started and whether a login service or a person started it.
- A fleet the Engine isn't keeping is named: nothing restarts its agents or brings them back after a reboot, and the command to fix it is given. `skein doctor` says the same.
- `skein doctor --edges` reads the outside calls of the whole `skein.edge.*` family from the Engine.
- `skein doctor` sizes the folders machine.toml lists under `[disk] watch` and names no tool's cache of its own: the Go build and module caches and golangci-lint's and Playwright's are gone from its disk lines unless `watch` lists their paths. `skein check` refuses a path that is not absolute.
- `skein check` and `skein doctor` list what each job's commands catch among the lines the job names as `examples` in machine.toml, and no longer read a repo's package.json or Makefile.

### Everything else

- The build moves to Go 1.27.5 and golang.org/x/net v0.64.0, which fix GO-2026-7052. A reverse proxy in Go's standard library spent CPU without bound on a response with many trailers, and skein's Engine client and socket reach that code.
- Every line of the Engine's log, a fleet's watch log and its watch crash log starts with its time in UTC.
- `skein log now` retries a GitHub write that answered empty or with a 5xx, three times. A line it still cannot write is kept on the machine ("kept, not lost") and written first next time.
- `skein --help` says in plain words what `proven`, `down` and `report` do. `assign`, which is not built, is no longer listed.
- The menu that bare `skein` shows at a terminal asks each question once. Its agent picker says how many names are above and below the screen.
- `skein stop` reads "held X down: a running watch leaves it down until skein up --apply", and no longer refuses work already on the remote because its branch tracks another branch.

### Upgrading

- Install `skein` and `skein-engine` together. They must be the same release: each refuses the other when they differ, and `skein engine restart --apply` fixes it.
- The Engine's door is now number 31, so each fleet's Engine restarts for it. `skein engine restart --apply` restarts it.
- Run `skein setup --apply` to rewrite the Engine's unit.
- A machine.toml that sets `shell` is refused by an older skein, so add it once this release is installed.

## v0.4.2 (10 December 2026)

Proven with Claude Code 2.1.340.

v0.4.2 also carries v0.4.1, which had no release of its own: read v0.4.1's notes below with these. v0.4.2 keeps the Engine and its workers small on a busy machine, gives a large database's space back at compaction, and has `skein send` say whether a note was delivered.

- An Engine worker no longer keeps hundreds of MB after it first reads a fleet's transcripts. The facts it reads are sent on in smaller pieces as they pile up, not all at the next half-second, and its Go memory is held to 256 MB, so it hands back what the first read took. `GOMEMLIMIT` still wins where it is set.
- `skein report --check` names each agent still stuck at the end of the night, where it said only how many.
- `skein send` to another project's agent names `skein send --project` as the way and no longer tells you to ask your own lead where that form works; the context note no longer says "for 0m"; and `skein stop` says "held X down: a running watch leaves it down until skein up --apply", which reads as a fact where it read as a warning.
- `skein doctor --edges` now reads the outside calls of the whole `skein.edge.*` family from the Engine (a kind asked as `family.*` answers the kinds under it, as `family.` does), `skein job` keeps a run the Engine did not answer for in a file and sends it again at the next take or release, so a busy Engine no longer drops runs from the job history, and `skein engine` reads the hook's p99 from the door's own table instead of saying the Engine holds no hook timings, and shows each fleet's last use and who used it (the door's number is 26).
- A terminal's reply to a query skein sent, such as the answer to a terminal-mode probe, is no longer typed into the answer of a question skein asks as plain lines (`--accessible`, `ACCESSIBLE`). In v0.4.1 such a reply could be read as part of a name or a yes. This takes go-console v0.24.2.
- `skein send` now waits for an agent to take its note with one call the Engine holds open and renews at its limit, not a question every 100 ms: on a quiet machine that was 158 calls a minute for each waiting send. What send prints and its exit codes are as before, and against an Engine that does not hold the call it asks every 100 ms as it did.
- The Engine's worker no longer reads a fleet's last 24 hours of events again on every round. It keeps the rows it read and asks only for newer ones, together with the Engine's count of the rows it already holds. When a row landed late or was deleted, the count differs and the worker reads the whole window again, so the round still sees what a full read would.
- A message from a person or another agent reaches a session that is working as plain context at its stop, not as a "Stop hook blocking error"; a stand-down and skein's own notes still block, and an idle session is woken as before.
- A few packages' tests start at once beside a held slot: `quick_packages` on a job in machine.toml (`skein job tests -- go test ./a ./b` of that many named packages or fewer takes no slot; whole-tree runs, `-race`, `-fuzz` and `-bench` still queue). A branch push's lint takes no `lint` slot either, and the repo-checks member has its own timeout, 180 s, `SKEIN_REPO_TIMEOUT` to set it.
- `skein report` reads each session's messages from the transcript its record holds, so `--check` no longer says hundreds of sessions name no transcript.
- An Engine worker on a quiet fleet no longer asks the Engine for every agent's held notes, binding, config and transcript facts on every round: it asks again once the answer is three seconds old, or at once after a write of its own, and reads each agent's held notes once a round, not twice. Commands and hooks still ask every time.
- `skein usage` reads only what the answer needs as a fleet's history grows: its tokens by kind read the week's tool calls alone, not every tool call the fleet's database holds, and its tokens by open item read only the sessions that worked an open item. Its memory follows the week and the open items, not the length of the history.
- `skein log now` no longer writes the time twice when the text already starts with an HH:MMZ time: that time is kept once.
- A compaction now gives a large database's space back. The machine's database, with millions of events, ran out of its memory at every compaction, so its file never shrank and stayed past its size limit. The copy is now built in memory of its own, only while it is made, so the database's own memory limit holds. A backup is made the same way. A compaction that began before the database's first fact also no longer fails because its copy's sequence came out ahead of the database's.
- A round whose read of the fleet's events doesn't come back no longer tells every lead that its working seats' hooks stopped firing. The round now says the events were unread and judges no seat's silence, stall or limit from them.
- `skein send --apply` now ends by saying whether the note was delivered (the receiver's hook took it) or is waiting in the receiver's inbox, not read yet. `skein status` adds to each agent's note how many notes wait in its inbox unread.
- The Engine's worker records each running agent's memory every five minutes, so `skein report` shows RAM per role instead of "no resource sample".
- A stop or remove no longer refuses work that is already on the remote because the branch tracks another branch. A commit any remote branch holds counts as pushed: a branch made from origin/main and pushed to its own branch without `-u`, and one whose upstream was deleted after a merge, used to read as unpushed or not known, and skein refused to stand its agent down.
## v0.4.1 (10 December 2026)

Proven with Claude Code 2.1.340.

v0.4.1 makes v0.4.0's Engine quicker and steadier on a busy machine. It answers commands and hooks while it takes in a long history. It keeps each database to a size and a memory budget, and it lets an agent's work go on when it is slow, saying why when it refuses.

- `skein report --check` judges a night from skein's own records and exits 0 when nothing stands open, 1 when something does (a dialog nobody answered, a note or event held too long, a stall, a failed notice, a start still queued) and 4 when something could not be read. The report gains Dialogs and Notes held sections and the starts let past the limit, and `[report]` takes `note_held_after` and `night_min`.
- `skein log now --apply` is no longer refused by the Engine with "the command reads its config from , and the worker from ...": the line it hands on now names the config folder and Claude home it read, as every other command does, so a seat's NOW line lands on the run log again.
- A start no longer goes ahead beside a claude whose command line could not be read in time: a process that stalls its read is unknown, not absent, and the refusal names its pid and says so in plain words. skein takes go-proc v0.35.0, which bounds each read at a second.
- The Engine answers commands and hooks while it takes in a long history. On v0.4.0, a machine with many transcripts kept the Engine busy for minutes, writing each fact of a transcript as its own query. `skein send`, `stop` and `start` timed out after 30 seconds, and hook events were dropped with "an event with no row could not be taken in". History now goes in short jobs, many rows per query, behind every request. A request waits for one job at most, tens of milliseconds. Between jobs the intake rests as long as the last one took, so it uses at most half of one core.
- A put of history that got no answer in time is no longer sent again at once. Its transcripts wait 30 seconds, so a busy Engine isn't given the same history every round.
- A job in machine.toml takes a `cores` key. `skein job` hands it to the run as GOMAXPROCS and go's `-p`, so a slot is worth that many cores and not the whole machine, and `skein check` warns where the slots' cores add up to more than the machine's cores less 2. Without the key a run keeps its own choice.
- The menu bare `skein` shows at a terminal asks each question once. A picked row used to leave its question on the screen twice: "What would you like to do?", "Which agent?" and "Every command".
- An agent whose context has stood over its warning's share for more than 16 MB of its transcript is warned, and its lead told, once for that climb, where it was told again every round all night.
- The Engine reads each agent's context rise only from what its transcript gained since the last round, so a round over a fleet whose contexts are high takes a few tens of milliseconds where it took seconds.
- `skein --help` says what `proven`, `down` and `report` do in plain words. `proven` no longer names make, which skein has not used since v0.3.0, or a fleet's seat. `down` says it takes the fleet off the Engine's list and that the Engine runs on. `report` says what was proven overnight. `assign`, which is not built, is no longer listed in the help.
- `skein status` no longer walks every agent's scratch and tmp, which took seconds on a machine with large ones. The Engine weighs them when it starts and every 10 minutes after, one folder at a time. Status says the last weight and how long ago it was taken. Until the first weigh, status says the folders are not read, never 0 B. `skein doctor` and the morning report still walk the folders when they run.
- The linter and the binary's build can have jobs of their own in machine.toml, `lint` and `build`: the lint member's golangci-lint runs and `task build`'s `go build` take a slot of the job where it is declared, at that job's `cores`, outside the tests' queue. Without the jobs nothing changes.
- `skein proven --hosted owner/name <tree>` asks GitHub whether the repo's own test workflow, run on a drain's pull request or the merge queue, passed on a tree and kept its proof. It reads only, needs no roster, and a forge it cannot read is no proof.
- The pre-push hook asks it when a push carries a `v*` tag, after the run logs, and skips the full tier for a tree the hosted proof holds. A tree with no proof, or a forge that could not be read, runs the full tier as before. A push to main or a branch never asks.
- A tool call is no longer refused because the Engine was slow. While the Engine is up, the tool-call hook waits for its answer until half a second before the hook's limit, then answers alone from local files. The heavy-job slot, the kill guard and the GUI guard still deny; message limits let the call through. The step's record is kept on disk and the Engine takes it in later, marked with how long it waited.
- A refusal for no answer says why. With the Engine down, every tool call is refused with "skein's Engine isn't running, so this tool call is refused and nothing ran", and how a person starts it. A push or an ask refused while the Engine is running says it didn't answer in 40 s and that nothing needs starting: try the call again.
- skein-engine holds each of its databases to two threads, and to a memory budget: 128 MiB for the machine's database and 256 MiB for each fleet's. Before, each one took DuckDB's defaults, a thread per core and most of the machine's memory, so the Engine could take the cores and the memory the agents need.
- `skein send` and `skein start` plan from what the Engine's worker read of the fleet a moment before, instead of reading every session on the machine again, and say how old that reading is ("what runs, as the Engine's worker read it 1.2s ago"). A reading older than 15 seconds, one made before a start, stop or park since, or one that left anything unread is never used: the command then reads everything itself, as before. A start still checks again, live, as it launches. `skein stop` always reads live.
- The Engine no longer treats an idle worker on call as a crash. A fleet it does not own gets a worker for each Command, which ends of itself after 50 seconds with none, while the fleet stays on call for 60. The Engine read that end as a failure: it logged "ended: exit 0; it runs again in 10s" and then "off the list", counted it toward the limit that holds a worker, and a few Commands in an hour held the worker, so the fleet's next Command had none to answer it. The end is now said once, as "on call ended", and counts for nothing.
- A tool call is no longer refused as "skein is not up" while the Engine is busy writing. The plain entry's answer waited for its own row and for every unsent event of its fleet to be written, behind whatever long job held the writer. Now the Engine answers first: those events are kept as unsent files and taken in below every request, in the background, and nothing is lost. An answer takes in what is unsent only when its agent's binding is not found, and every wait inside an answer ends at the time the hook gave up.
- The Engine's door answers a read of its own run: since when it has been running, whether the login service started it or a person by hand (which does not come back at login), and how long it was down before.
- engine.log says a delay in taking in events is a delay. When events with no row wait, it says once how many are on disk, how old the oldest is, that none is lost and that each is tried again every 2 seconds, and says so again when they are taken in. It used to repeat "could not be taken in: context deadline exceeded", which read as a loss.
- The Engine's door says each listed fleet's keeping state: kept since a time, or held since a time after N ends, with the time of its last round, and engine.log says a held fleet in the same words.
- `skein status --json` says how far the fleet's history is taken into its record, as the Engine's worker last found it, under `intake`: transcripts and bytes taken of those listed, how many files wait to be written, the longest wait, and when the pass ended. Nothing is said before the first pass, and a progress file that can't be read is listed as unread.
- A tool call skein's hook refuses names its reason as one of `engine_down`, `engine_slow`, `door_mismatch`, `engine_unread`, `event_unread` or `not_set_up`.
- skein send to another project's agent now names the form that works, `skein send --project <project> <agent> "<text>" --apply`, in the refusal that said only that it reaches its own project's agents.
- A person's command typed in an agent's session (where SKEIN_AGENT is set) that skein refuses as the agent's now says why and what to do: it ran in that agent's session, so skein can't tell a person from the agent, and a person runs it from a terminal outside any agent session. The rule is the same.
- The Engine's door says what its background jobs are doing: each database's writer and the intake below it, busy with what since when, the writes waiting and how long the oldest has waited, and how long the last transaction took; anything the Engine did not read says so.
- `skein engine` with no command prints the Engine's state in plain words: since when it runs, how fast it answered, each fleet it keeps with its last round or why it stopped keeping it, what its background jobs do, what waits for room and the hook's p99; what could not be read says unread, and `--json` gives the same fields. With the Engine down it prints one line and ends not ready.
- skein-engine prepares the statements its writer runs most, a work piece's two, a session's row and an event's row, once on each connection, and runs them again from there. It used to parse and plan each one every time it ran, which was most of what taking in history cost. A put of a session's 40 work pieces takes about a quarter less time, so a request waits less behind the intake.
- A tool call refused because skein's Engine didn't answer now ends with a line a script can read, such as `reason: engine_down · retry: no`, and says to tell your lead where a retry won't help. Each such refusal is also kept as one line on disk with that reason, so refusals while the Engine was down can be counted once it is back.
- A fleet the Engine isn't keeping is now named: "The Engine isn't keeping acme, so nothing restarts its agents or brings them back after a reboot", with the command to run in its folder. `skein doctor` says the same.
- skein-engine writes the events each skein command records, about nine a hook, as one statement, not one each. Each was planned on its own before, which was about a fifth of the Engine's database time on a busy fleet.
- The machine's database no longer grows a row for each read a skein process asks the Engine: a call that returns ok within a second is counted in memory and written as one sum row a minute for each kind (its `count` and total time), and an error, a refusal and a slow call are still one event each. `skein doctor`'s count of the outside calls reads the sum rows' counts.
- A stamped build to try before a release is now one command, `task candidate VERSION=vX.Y.Z-rc.N`, which builds `skein` and `skein-engine` into `.tools/candidate` from any clone; `VERSION=` on the command line now sets a build's stamp, and `skein-engine --version` says which build it is.
- The Engine writes a session's work pieces as one statement of many rows and one that closes each kind's chain, not two statements a piece, and a hook event's insert no longer counts the rows first, so the intake holds the database's one writer for less time.
- An agent can read the Engine's state: `skein engine` and `skein engine --json` answer the hub and every other agent, as they answer a person, so the fleet's lead sees how the Engine is doing at any point. They had been refused with "the engine commands are a person's". The commands that change the Engine, `start`, `stop` and `restart`, stay a person's, and an agent is still refused them.
- `skein engine` says what each database the Engine holds open takes: its memory, by DuckDB's own tag, any temporary files it spilled to, and its file and write-ahead log on disk. `--json` gives them as `databases`. A value the Engine could not read says unread, never 0.
- `skein engine` also says the Engine's own Go memory, its heap in use and all the Go runtime took from the system, apart from what its databases hold. `--json` gives it as `go_memory`.
- A fleet that sets no budget no longer has skein status or its worker ask the Engine for the month's usage, and a worker asks for it at most once a minute instead of every round, which took most of the Engine's time between commands. A budget only warns, so a minute's delay changes nothing you would see.
- A worker round and a status read ask the Engine for a fleet's session bindings, and for its instances, in one call each, where they asked once an agent and several times over. Door number 20.
- `skein engine` says the Engine and each process it started by footprint, the figure `footprint -p` gives, beside RSS, which counts memory freed and not taken back; a worker's own Go heap; and the door's calls by route and by the command that made them, the last minute's and the total, with the mean and longest time. `--json` gives `processes` and `routes`.
- A command's calls to the Engine share one connection to its socket instead of opening one each.
- The Engine prepares the reads it makes for each agent every time a fleet is read (its binding, its held notes, its last launch) once a connection, and runs them again from there: such a read takes about half the time it did.
- The Engine keeps each fleet's last reading and hands it out with its age, so skein status, send and Skein Web's pages can take one reading instead of each building their own. A reading older than fifteen seconds, or one a build is replacing, says so, and a fleet with none says none.
- The Engine's service now asks the system to schedule it as interactive (launchd's `ProcessType`, systemd's `CPUWeight`), so a machine busy with builds no longer throttles it below them, and a held `skein job` command and the Engine's workers run below the Engine's answers. Run `skein setup --apply` to rewrite the Engine's unit.
- A restored fleet's changes reach the page again at once: the Engine wires a fleet's database to its stream each time it opens it. A fleet let go closes its database without holding up the other fleets' hooks and calls while the close runs.
- A watch round asks the Engine for an instance's lead only for a throwaway's name the roster gives no lead, once an agent, in place of once for every open item of every agent: fewer calls, and far fewer rows in the machine's record.
- `skein log now` retries a write that GitHub answered with an empty or cut-short answer, a 5xx or no answer in time, three times with a pause, and writes the line once. A line it still cannot write is kept on the machine, the command says "kept, not lost", and the next `skein log now` writes it first.
- `skein status` answers from the reading the fleet's Engine worker keeps while it is under 15 s old, saying how old it is on its first line, and `status --json` carries it as `reading`; an older reading is said so and the fleet is read live. `skein send` and `skein start` plan from the same reading's world, falling back to the one kept in the cache folder.
- The Engine closes a fleet's database once nothing has asked for it for 10 minutes, giving its memory back, and opens it again at the fleet's next hook, command or worker round. The fleet stays owned, and a backup or an export in progress is never closed under.
- skein's record of its own outside calls no longer grows for good: a successful call's row is kept 2 days and a failed one's 30, then each day is rolled up into one row a kind with its count, failures and times, kept for good. The machine's database is swept too, and a parser's checkpoint is kept only for a file still being read. `edge_ok_days` and `edge_failed_days` set it, in machine.toml's `[store]` and skein.toml's `[record]`.
- `skein log now` writes the day's log as a commit through GitHub's git data API (a blob, a tree, a commit, then the default branch moved to it, never forced), so a log past about 136 KB takes a line again where GitHub's contents API answered HTTP 500. A branch that moved meanwhile is read again and the line written on top of what landed.
- A database file now shrinks after its sweep deletes rows. Once a quarter of the file is free space, skein-engine puts a fresh copy in its place, so the disk gets the space back. Writes and reads wait at most 150 ms for it. A compaction that can't finish leaves the file as it was, and the fleet's ledger says what it did or why it didn't.
- A slow Engine no longer stops agents' work. When skein's Engine doesn't answer a tool call in time, or answers that it is of another release, as it does for a moment while a new skein installs, the tool call goes ahead, decided by what the hook can read itself, and is recorded as answered without the Engine. Only a push past the gate and a question to a person still wait for the Engine's answer and are refused without it. A stopped Engine still refuses every tool call.
- `skein doctor` says how many tool calls in the last hour went ahead without the Engine's answer, and how many were refused for want of it.
- The menu's agent picker, when the roster is longer than the screen, says how many names are above and how many below, so a long list no longer looks as if it ended at the screen's edge.
- A branch push runs the repo's own whole-tree checks only when it changes the Taskfile, `gate/`, `hooks/`, the workflows, the module graph, the tool pins, GoReleaser's config or those tests' own folder. A push of Go code, docs or change files alone runs none of them and stays within seconds; the drain's hosted run, a push to main, a `v*` tag, `SKEIN_PREPUSH=full` and `task verify` still run them all.
- A command that ends just as skein sums its quick outside calls no longer loses them: every call it made is in the Engine's record and in `skein doctor`'s counts.
- A quiet fleet's database now closes after ten idle minutes: the fleet's own worker no longer counts as using it, only a hook, a command or a page does.
- The Engine keeps what each fleet's worker sends it of its agents' configurations again. Its socket refused every send past 64 KiB, and a fleet of more than about a dozen agents sends more, so nothing was kept. Those sends now take up to 1 MiB, about 170 agents' configurations; every other call keeps the 64 KiB cap.
- A database now has a size limit beside its age limit, whichever comes first: `max_size` under `[store]` in machine.toml for each fleet's database, 256M when unset, and `machine_max_size` for the machine's, 512M when unset. Past it, the sweep deletes the oldest rows until the database is under the limit, skein's own outside calls first, and the compaction after gives the file's space back. `"unlimited"` or `"0"` turns the size limit off, and `skein check` prints each limit as it read it.
## v0.4.0 (9 December 2026)

Proven with Claude Code 2.1.340.

v0.4.0 runs a fleet unattended for long stretches. Its state lives in databases that one program per user, `skein-engine`, keeps. **It is breaking, and nothing from v0.3 is migrated.** The steps below move a v0.3 fleet onto v0.4 and leave v0.3's files unread. `skein` and `skein-engine` must be the same release. When they differ, each refuses the other and says so. `skein engine restart --apply` fixes it.

**Upgrade from v0.3.**

1. With the v0.3 binary, run `skein down --apply`. It stops no agent. Then stop the agents as v0.3 does. Let every inbox empty first, since notes left in v0.3's inbox files are not read.
2. Install v0.4.0, with `skein` and `skein-engine` together.
3. In each fleet's folder, run `skein setup --apply`, then `skein up --apply --watch` once. Setup removes a project's own watch unit from before the Engine, and on macOS the old view's launchd agent. Up hands the fleet to the Engine, which installs the Engine's login unit.
4. Run `skein check` on your roster. It refuses each removed key by name (see Other changes). It warns of each `[defaults]` deny glob that puts a flag between wildcards, such as `Bash(git push * --no-verify*)`. Replace each with the `[rules]` table check prints, then run check again.
5. Restart every agent. Until it restarts, a session started before the upgrade reads its roster as unread. An agent that ran before the upgrade is not stood down for being idle until it gets a ticket or starts fresh.

**What doesn't carry over.** Delete v0.3's files in `~/.local/state/skein` by name, before the first `skein up` if you can: `index-*.db`, the `spool` folder, `runs.jsonl`, `cli-runs.jsonl`, `launch.json`, `session.json`, `stopped.json`, `notified.json`, `notify-retry.json` and `projects.toml`. Do not delete the whole state folder, which holds the new databases.

- The ledger starts new, so `skein report` shows nothing from before the upgrade.
- Queued starts are forgotten, so ask again.
- Holds are forgotten. An agent stopped under v0.3 is not held down, so stop it again if it should stay down. `skein up` may start an agent that had finished or was left down, resuming it, so read `skein plan` before you run it.
- Each agent is bound to its session again at its next start.
- Register each project again with `skein projects add`, or with `skein setup --apply`.

**What does.** Agents resume their conversations. To start one fresh, run `skein start <name> --apply --fresh`.

**Recommended backup.** Keep a daily backup. Add this to `machine.toml`, then run `skein check`:

    [backup]
    to    = "~/Backups/skein"
    every = "24h"
    keep  = 7

**Claude Code.** `skein status` says in one line when the machine runs a Claude Code version outside the ones this release was tested against. It names 2.1.340, the version the release was proven on.

### What's new

- **skein-engine.** One program per user owns each fleet's database, runs its rounds and serves the live view.
- **Long-run guards.** Crashed agents restart, stalled jobs and hung rounds are caught, and every limit is a setting.
- **Decisions.** An unattended state records a question, and `skein send --decides` answers it.
- **Token use.** `skein usage` shows tokens per agent and by kind of action.
- **Log, export and restore.** `skein log now "<text>" --apply` writes your NOW line. `skein restore` puts a backup back.

### Known limits

- While the Engine is down, the hook's unsent folder grows until the Engine starts and takes it in.
- While the Engine is down, outside-call and forge-call counts are not kept.
- After a crash, call counts can undercount, since a crash loses calls not yet sent in a batch.
- Windows isn't supported. Use WSL.

### The Engine

- **What it is.** `skein-engine` is one per user, run by the login service: launchd (`dev.skein.engine`) on macOS, a systemd user unit (`skein-engine.service`) on Linux. Its unit runs the `skein-engine` beside `skein`, never one found on PATH. A second one for the same user is refused.
- **Fleets.** `skein up --apply --watch` hands a fleet to the Engine, which runs its rounds in a worker process of its own, with the PATH, HOME and config home of the shell that ran up. A fault in one fleet's worker ends no other's. A worker that ends runs again after 10 seconds, the pause doubling for each further end. Five ends in 30 minutes hold it until its fleet is handed over again.
- **A unit with its own temporary folder.** `skein up --apply --watch` hands the fleet over when the Engine's unit runs with another temporary folder than your shell, as launchd's does. Before, after an Engine started from the shell had stopped, up waited on that Engine's old socket and refused the hand-over.
- **Taking a fleet off.** `skein down --apply` takes the fleet off the Engine's list and stops no agent. The Engine and its unit stay.
- **Start and stop.** `skein engine start --apply` starts a stopped Engine and lists the fleets it resumes. `skein engine stop --apply` stops it, and it stays stopped until started. `--park-first` parks each idle agent first. `skein engine restart --apply` stops it and starts it. `skein engine log` prints the last 50 lines of its log.
- **A stop is recorded whole.** `skein engine stop --apply` no longer ends with "this run was not recorded whole". A run the Engine did not take is kept in skein's state folder, and the next run that finds the Engine up sends it. Any other run that finds no Engine says its record is kept and will be sent.
- **When it starts by itself.** `up`, `start`, `run`, `park`, `send` and `backup --apply` start the Engine when it does not answer, through its unit where one is installed, else the `skein-engine` beside `skein`. An Engine started that way is not kept up at login, and the line says so until `skein up --apply --watch` installs the unit. An Engine not up within 30 seconds refuses the command, which ends not ready (exit 4). `skein stop`, an agent's own commands and the hook never start it. `skein down` and `skein release` refuse while it is down and end with exit 1, starting nothing.
- **A slow Engine.** On a loaded machine, a start, `skein adopt` and `skein send` wait as long for a write through the Engine as the Engine may take to answer one, 30s, before they refuse. Before, they gave up after 2s while the Engine was still making the fleet's database, and the start or the note failed with the Engine up. An Engine that is not there is still refused at once, and one that never answers is named with the call and how long it was given. A hook keeps its own few seconds.
- **While it is down.** A tool call in a session skein started is refused, saying skein is not up. A prompt and a stop are never refused. `skein stop` asks for the stand-down itself and says its lines are not recorded.
- **Coming back.** The service manager restarts a dead Engine. `[engine]` in `machine.toml` sets `restart_pause`, the pause before each start (60s unless set), and `restart = "off"`, which leaves a dead Engine stopped until your next login. `skein setup --apply` writes both into the unit.
- **Hung rounds.** A round past `round_limit` (15m unless set) writes every goroutine's stack to the worker's log, and the Engine runs it again.
- **Its log.** A new file starts at local midnight, and `log_keep` (7 unless set) are kept. A crash's trace goes to `engine-panic.log`, which `skein engine log` names when it holds anything.
- **Login, not boot.** The Engine starts at your login. Starting it with nobody logged in is yours to set up: a login item on macOS, or `loginctl enable-linger` on Linux. An agent can run none of the `skein engine` commands.
- **What the worker applies.** `up`, `start`, `run`, `release`, `park`, `stop`, `send`, `remove` and `team` plan in your shell. The fleet's worker applies the plan, one round at a time, and applies nothing if the fleet's plan has changed since you read it. Where the Engine has no worker for the fleet, the command refuses, says why, and ends not ready (exit 4).

### State, backup and retention

- **Rows, not files.** The machine's database and one per fleet sit in skein's state folder, each written through one writer. Fleets, launches, holds, bindings, notices and the project registry are rows. A database newer than the program is refused.
- **Growth.** `skein doctor` shows each database's size and its growth a day. `store_growth` under `[disk]` in `machine.toml` warns when one grows faster than it says (1G a day unless set, 0 turns the warning off).
- **Retention.** Each session's detail (events, tool calls, API calls, steps and cost lines) is kept `keep_days` after Claude writes its total. The default is 400 days. `[record] keep_days` in `skein.toml` sets it for a fleet, else `[store] keep_days` in `machine.toml`. Facts of a run, messages, decisions and the ledger are not aged out. The Engine sweeps each database at start and every `sweep_every` (24h), and writes a `swept` ledger line per table. A long note's file goes `note_keep_days` (7 unless set) after delivery.
- **Ledger.** `skein verify` checks each machine's ledger chain. It exits 1 where one breaks, and 4 where the Engine could not be read.
- **Backup.** `[backup]` in `machine.toml` sets `to`, `every` and `keep`. The Engine copies each database to `to` every `every`, keeping the newest `keep` (7 unless set). `skein backup --to <folder> --apply` writes one at once. `skein doctor` says how old the newest copy is.
- **Restore.** `skein restore --from <folder>` plans the restore, naming the backup, its age and the ledger lines written since. `--apply` puts it in the database's place, keeps the one replaced beside it, writes a `gap` line into the ledger and checks the chain. `--machine` restores the machine's own database. Only a person applies it.

### Long unattended runs

- **Restarts.** An on-demand agent that went down with live work starts again through the plan, under every start check. Live work is an open ticket, or a commit or change in its folder that no remote holds. Restarts wait `restart_after` (30m) after the last start, then `restart_gap` (1m), doubling each time. After five starts that ended by themselves in `restart_window` (2h), the agent is held and its lead is told once. `skein start <name>` starts it. A stop, park or stand-down a person or lead asked for stays down.
- **Idle with live work.** An agent idle at its prompt for `quiet_after` (30m, in `machine.toml`'s `[notify]`) while holding live work is told to its lead, once per idle spell.
- **Usage limits.** A turn that ended at the account's limit reads idle with `limit, until 14:40Z`, the reset. After `limit_resume_after` (5m) past the reset, skein sends the agent one note to carry on. A turn that ended on another API error is continued after `turn_retry_gap` (2m). After `turn_retries` (3) failed turns in a row, the lead is told once.
- **Unattended states.** In a state with `unattended = true`, notices still go to the lead, and a step to a person is cut, its row kept, until the state is attended again. `tell` in `[states.<name>]` names the kinds that still reach a person: `info`, `ask` or `approval`. A question from an agent `ask` names is recorded, and the agent carries on with its own default. Its lead gets the line that decides it: `skein send <asker> "<answer>" --decides <ask> --apply`. `ask_mode = "block"` lets such a question wait for a person.
- **Notices to you.** A notice reaches you only by a `[[notify.route]]` in `skein.toml`. With no route, nothing is sent. `operator = "none"` marks a project that tells no person. A notice that can't be sent shows in `status`, `doctor` and the view, with how many, since when, the last try and its error.
- **Disk.** The Engine prunes agents' folders daily, and hourly below `[disk] available`. Scratch untouched for `scratch_days` (7 unless set) goes. Unsaved work and live agents' folders never do, and each deletion says why.
- **Heavy jobs.** A job holder whose run uses no CPU time for `stall_after` (30m, in `[jobs.<name>]` in `machine.toml`) is shown as stalled, and its lead is told once. Nothing is ended. `skein job stop` ends it.
- **Context.** When an agent's context passes `context_warn` (80% unless set), the agent and its lead each get one note, once per climb, asking it to write its queue state to the run log before compaction.

### Tokens, budgets and reports

- **Budgets.** `[budgets]` in `skein.toml` sets `per_run` and `per_item` tokens, and `warn_at` (80 unless set). A kind's file may set its own `budget`. Tokens are input, output and cache writes; cache reads are left out. A budget warns and never stops an agent. `status` and the morning report name each agent or item at `warn_at`, and the lead is told once per item through its inbox.
- **Usage.** `skein usage` shows each agent's tokens over a day and a week, with its account and ceiling, then the week's tokens by kind of action and the cache's share of input by model. Without the Engine, tokens are unread, never 0.
- **Morning report.** `skein report` counts every session an agent had in the window, not only its current one. The night in numbers gives each agent's restarts, failed turns and minutes run. `[report]` sets the flags for restarts and failed turns (3 each) and `wake_within` (1m). A session whose transcript can't be read is listed under Not read.
- **Context rise.** `status` shows how fast each agent's context rises, and the time left at that rate, from its replies over `context_window` (30m unless set).

### Status and the view

- **States.** An agent's state comes from Claude Code's hook events first, read from the Engine. An agent idle at its prompt reads idle, and stop settles on it. A wait that Claude's session list still holds, set before the session's last tool call, reads as working. With the Engine down, `status` and `plan` read Claude's records and say the hook events are unread. Each line names the agent's model, effort and account, and a queued agent names the limit that holds it.
- **The live view.** The Engine serves Skein Web, every project on the machine, on `view_addr` in `machine.toml` (127.0.0.1:7420 unless set), loopback only. `skein view` says where it answers and starts nothing. To read it from a phone, put Tailscale in front: `tailscale serve --bg http://127.0.0.1:7420`.

### Other changes

- **Removed flags.** `skein up --foreground` and `--log` are gone. The fleet's lines go to `watch.log` in the state folder, and a crash trace to `watch.crash.log`.
- **Removed keys.** `check` refuses each of these by name: `wake_window`, a top-level `standdown`, a phase's `rollout`, a kind's `ttl`, `[budgets] skein_overhead` and `[[verdicts]]`. A setting inside an `[[agent]]` or `[[kind]]` block is refused, and the file it belongs in is named: `agents/<name>.toml` or `kinds/<kind>.toml`.
- **Removed commands.** `skein check --suggest` is gone. `skein doctor` keeps no index, so its `--rebuild-index` and `--apply` flags are gone too.
- **Misspellings.** `check` suggests the nearest name for a misspelt table, such as `[teamz.core]`. A misspelt security table, such as `[rulez.irreversible]`, is refused.
- **Trust.** A start marks its folders trusted in Claude's config home first. `trust_folders = false` in `skein.toml` turns that off.
- **Another account's session.** `account_dialog` in `skein.toml` says what a start does when another account wrote the session in the same Claude home. `fresh`, the default, starts fresh with its brief. `resume` resumes past the dialog with Claude's own switch. `report` resumes into the dialog and tells the lead through its inbox.
- **Messages.** Past `message_max` in `message_window`, a message to a teammate waits in its inbox. Only past `message_ceiling` (30 unless set) is one refused. A note about a ticket is dropped, unread, once that ticket closes or moves.
- **A stand-down in a busy moment.** A watch that was slow to start its first read of the ledger could miss the closes of a `skein stop --all --apply` made just after, and start its next round a minute later. It now counts every line written after it was set up.
- **Remove takes the worktree.** `skein remove --apply` now also removes the agent's worktree, once the agent has stood down and the worktree has nothing uncommitted and nothing unpushed. It removes only a worktree skein added under the project's agents folder. A folder the roster names, a folder a launcher made, a clone of its own and the main clone all stay where they are, and the plan says why. A worktree with unsaved work is refused before anything changes, and the refusal names what is unsaved.
- **Exit codes in the help.** The help for `config diff`, `doctor`, `plan --capacity` and `proven` names the codes each command ends on. It no longer names 69, which none of them returns: each ends failed, 1, where the help said 69, and `config diff` ends 1, not 2, when something changed.
- **Free memory under Rosetta.** On a Mac with Apple silicon, the Intel build of skein run under Rosetta read the machine's free memory as a quarter of what it is, so its memory check could hold starts on a machine with room for them. It now reads what the Apple silicon build reads.
- **The mark and the banner.** skein's mark is three geese in one tile, light or dark with the theme. Only help, `version`, `init`, `setup` and a bare `skein` draw the banner: the block letters, shaded teal to indigo where the terminal has 256 colours, the tagline, and `⠕` before the version. `view`, `run --wait`, `wait` and `tui` open with one line, `⠕ skein v0.4.0` and where, such as the view's address. Every other command prints its answer first.
- **Slow git on a loaded machine.** A short git read, such as the one that finds a roster's clone, is tried once more when it runs past its limit, as a fetch and a status already were. `check`, `status` and `doctor` no longer warn that the roster's lag was not read because one start of git was slow.

### Packaging

- Every archive holds `skein-engine` beside `skein`. The Linux `.deb` and `.rpm` put it at `/usr/bin/skein-engine`.
- It is built with cgo, for DuckDB, on each system's own runner. On macOS it needs macOS 15.0 or later. On Linux it is statically linked, so the packages depend on no other package.
- Built without cgo, `skein-engine` has no database and does not start. `THIRD_PARTY_NOTICES` carries DuckDB's licence files too.

## v0.3.0 (6 December 2026)

Change your roster before you upgrade: v0.3.0 refuses three old places in it. Write a phase's
roles, repos, unattended and ask under `[states.<name>]`, not `[phases.<name>]`; the push gate's
`[gate]` keys as `[rules.irreversible]` `tags` and `allow_paths`; and the runtime's keys under
`[runtime.claude]`. A roster that still uses one is refused, naming the line. skein's exit codes
are now seven, the same for every command, and the brief's contract is 2, so update the skein
plugin and the binary together on every host. Also new: the watch as a systemd user unit on
Linux, a hash-chained ledger, the view's API under /api/v1, and a build from public modules with
`task` in place of make.

This release was tested on the Mac only: Go tests, the race detector, the acceptance suite, lint, a 10 second fuzz of every target, the browser journeys and the parity. It is built for Linux by cross-compiling and was not run on Linux.

- **On Linux the watch is a systemd user unit.** `up --apply --watch` writes `~/.config/systemd/user/skein-watch-<project>.service` and has `systemctl --user` enable and start it, so a watch that dies runs again and a login brings it back; `down --apply` disables it and deletes the file. It logs to `watch.log`, and up says the step that keeps it running after you log out, `loginctl enable-linger <you>`, which is yours to take. A unit of that name skein did not write is left alone, and with no systemd user session up says so and writes nothing.
- **skein builds from public modules alone.** `go install` of skein no longer needs access to a private repo: the owner's shared code it uses comes from go-files and go-run, and `skein version` prints what it printed before.
- **The disk guard reads free space on Windows and freebsd too.** The free space of the volume skein's state folder is on is now read through go-files on every system it builds for, where before Windows and freebsd left it unread. The fix line printed for a folder others may write quotes a path holding a quote as '"'"' where it printed '\'', which a shell reads the same.
- **The push gate's hold no longer cites a design number.** When the phase cannot be read, the refusal says the push is held until it can, and why, with no internal reference.
- **hold_awake keeps a Linux machine awake too.** With `hold_awake = "while-working"`, a running session holds `systemd-inhibit`'s idle lock, which ends with the session. Where the tool is missing, or logind or polkit refuses the hold (an ssh or headless session), the session starts anyway and its start event says the machine may sleep.
- **Help text says each rule in plain words.** `skein help` no longer points at design documents by number; the help for team, adopt, config, diff, doctor, plan, status, usage and hook says what holds instead.
- **The view's List says an outside session's own state.** A session outside the roster reads idle, working or unknown beside the outside icon, on the table and on the phone, where it read "outside" for every state; its name no longer carries a second "outside" tag, and one with no description is an "outside session" in its panel as in the List.
- A start's worktree, the roster clone's fast-forward and skein rename's worktree move work again on a machine whose global git config names a config hook (hook.<name>.command), on git 2.54 or later: they read none of the account's git config, so they run none of its hooks.
- **`skein job` and `skein proven` know the Taskfile.** `skein job` sees that `task check`, `task verify`, `task release-mac`, a push through the hook and the heavy browser tasks take their own slot, as it saw the make targets, so it does not wrap them twice; and `skein proven` takes an E2E verdict that names `task verify` as it takes one that names `make verify`.
- **Breaking: skein's exit codes are seven, the same for every command.** 0 is done (and needs you, and stopped at), 1 failed, 2 usage, 3 busy, 4 not ready, 5 refused and 6 declined. The old 64, 69, 75 and 78 are gone: a wrong command line ends 2, a guardrail that held ends 5, a roster that is not there or does not load ends 4 with the line to type, and `skein check` on a roster with problems ends 1 with every finding printed. `skein plan` and `skein config diff` end 1 where they found a difference, not 2. A script that branched on the old numbers reads these instead: `skein --help` ends on the table, and docs/exit-codes.md says what each code means and what became of each old one.
- **The view's API is under /api/v1.** `skein view` serves every route of its contract under `/api/v1`, such as `/api/v1/projects` and `/api/v1/p/<project>/snapshot`, and the page reads them there. An old path such as `/api/projects` answers 404 with an error that names its route under `/api/v1`; `/healthz` and the pages stay where they were.
- **The ledger is a hash chain.** Each line skein writes to `runs.jsonl` now carries `seq`, `payload_digest`, `prev_hash` and `hash`, chained onto the line before under one hold across processes, so two skeins appending at once never take the same place. The first chained line after older, unchained lines starts the chain at seq 1.
- **A stop ends sooner.** `skein stop` and `stop --all` look again every quarter second while an agent stands down, not every 2 seconds, so a clean stop no longer waits out a whole 2-second pause after the session has answered.
- **The view's API says which bound a request was past.** A window longer than an agent's, a history's or a relations route answers (30 days, or `cleanupPeriodDays` where Claude keeps transcripts longer) is refused with 400 and `"code": "window-cap"`, and a history of more than 2000 buckets with `"code": "page-limit"`. A history of exactly 2000 buckets, refused before, is answered.
- **skein prints through go-console.** Its look, questions, menus, progress and banner come from the shared go-console module now, in skein's own words and colours, so what you read is what you read before, with four small differences: three dots of the geese beside the banner's name are drawn in the action colour where two geese cross, the S of the name is go-console's, a long path in a "would write" row is kept on one line rather than broken at a slash, and each menu says under its title how to answer it on the command line (`--team`, `--file`, `<agent>`, `<command>`). No banner is drawn for a screen reader, as before.
- **send and park answer at once while a round runs.** At the machine cap a watch's round holds the round lock past a minute. A send no longer waits for it: the note is held and the round delivers it. A park waits 5 s, not 20, and says who holds the lock. Reading what runs also asks the launcher about its sessions eight at a time, asks the forge about idle agents' tickets eight at a time, and parses the run log once while it is unchanged.
- **git's writes are recorded.** Each clone, worktree add, copy of ignored files and fast-forward skein makes is now an edge event in the record, under the adapter git/write, as its other outside calls are; a failed one carries its reason.
- **The watch's service calls are recorded.** Each install, removal, restart, start and state read of a project's watch under the machine's service manager is now an edge event in the record, under the adapter service, as skein's other outside calls are; a failed one carries its reason.
- **The brief contract is version 2.** A session's brief now drops what does not fit under its cap and says what it dropped, so the contract between skein, its hooks and the brief moves from 1 to 2. Update the skein plugin and the skein binary together, on every host: a hook still on contract 1 prints the contract-mismatch line, records `contract.mismatch` and drops its events until both are on 2.
- **Building skein from source is a task, not make.** The Makefile and the shell scripts under `scripts/` are gone: `go tool -modfile=tools/task.mod task build` builds `./skein` with the view's page in it, and `task install` puts it in `$GOBIN` (or `~/go/bin`), replacing the old binary in one rename, so a running skein is never left half written. A release is `task release`.
- **The gate reads `git commit`'s short flags as git does.** A deny rule for `-n` now also holds `-n` inside a cluster of short flags (`-an`, `-anm`), where it was let through, and still lets a value through (`-uno`, `-mn`, a message that opens with a dash). A letter `git commit` does not know holds the word, closed.
- **The view's reads of Superset's terminal titles are recorded.** Each superset snapshot the view runs for its outside sessions' titles is now an edge event in the record, under the adapter superset/titles, with the bytes it read; an answer from its 15-second cache is no call and no event, and a failed snapshot carries its reason.
- **Reads of Claude's login are recorded.** Each time a start or doctor reads whether a config home is signed in, the read is now an edge event in the record, under the adapter runtime/claude/login, named by the home's label, never its folder; a login that could not be read is a failed event.
- **A start at the cap parks one agent, not every idle one.** A start waiting for room parks the agent idle longest past its park_after (else the longest idle), one per start, and once that park lands it starts the agent it was asked for in the same call. Before, it parked every agent idle past its park_after (twelve for one start) and left the asked agent queued.
- **A stop never closes a session skein did not start.** tmux refuses to close a session without skein's labels, and Superset a workspace without skein's tag, whatever handle names it, and says which one (R2).
- **machine.toml takes `[guards] scratch_warn_bytes` and `scratch_warn_files`.** They set the size past which doctor will report an agent's scratch folder, 2 GiB or 200,000 files unless set. A value below 1 is refused with its line, and a misspelt key is named with the nearest one.
- **A gate rule's flag is read as the command reads it.** A rule naming a flag, as `-n`, now matches only a word the command takes as an option: inside a cluster of short flags (`-an`), with its value attached (`--flag=1`), or, in git, as a prefix git takes for it. The same flag after git's `--`, or as the value of an option such as git commit's `--message`, is let through; after another program's `--`, which may hand it to a child, it is still held.
- **`skein send` reads its held notes' tickets in one GitHub call.** A send sweeps only the agent it sends to, asks GitHub once for all the tickets that agent's held notes name, and keeps the answer for 5 minutes in `tickets.json` in skein's state folder, so the next send within those minutes asks nothing. Before, each send asked once per held note across every on-demand agent, and two fleets sending used up the account's GitHub API budget.
- **Reading a transcript costs in line with its length.** A transcript of 16 times the lines takes no more than 18 times the memory to read, so a long-running agent's session costs the view and the report in proportion to its length, never more. A test now holds the parser to that.
- **A clone, a fetch and the access check log in where your git config names a hook.** git 2.54 runs a hook your global config names (hook.<name>.command) beside the hooks folder, so skein refused the run. Now it runs it again with your credential helpers alone of your config, in your own home: the login is made and your hook neither stops it nor runs. Every other config is read as before, its url rewrites and ssh command with it.
- **A roster may write its phase rules as `[states.<name>]`.** roles, repos, unattended and ask are read there, and the gate holds them as it held `[phases.<name>]`'s; rollout stays in `[phases.<name>]`.
- **The brief carries the role card whole.** The card file the roster names (`card`) is now in the brief after its fixed lines, under `--- role card: <path>`, instead of only its path, so an agent starts knowing its role. Under a small cap the instruction files go first, then the end of the fixed lines, and the card last, only when it alone passes the cap; the brief's Dropped list says what went. A card that is also an instruction file is carried once, and one that can't be read is said to be unread.
- **`skein job stop` returns once the slot is free.** A stop could return in the moment the ended run was still letting go of its slot, so a heavy run started right after could find the slot taken and queue behind a run that had already ended. It now waits until the slot is free or another run has taken it and says whose it is, as long as `StopWait` allows (B-716).
- **`skein job` masks the secrets in a command.** A token set inline, such as `GITHUB_TOKEN=… make release`, is masked in the command the slot holds and in what `skein job` lists, as text and as `--json`. The command itself still runs with it. The job says how many secrets it masked, and so does the listing, which also masks a holder that an older skein wrote unmasked.
- **A note sent with `--ticket` is counted against its ticket.** `skein send --ticket owner/repo#N` wrote its ledger line with the ticket only when the note's text held the url, so a session a dispatch started read as working on nothing; the line now names the ticket the note carries, from the flag or the text.
- **`skein doctor` prints the policy floor for a person to install.** Claude's managed settings file for the roster (only its hooks run, telemetry locked off, and bypassPermissions disabled unless an agent of the roster runs in it) and the admin path it goes to. skein writes the file nowhere and never asks for sudo.
- **Every size is written one way.** The few sizes still in MB or GB (a resume's transcript, the morning report's RAM column, the machine's derived limits) now read MiB and GiB, as the rest of skein does.
- **`[phases.<name>]` is refused where it sets roles, repos, unattended or ask: write them under `[states.<name>]`.** The refusal names the file, the table's line and the new table, and a roster that writes both tables is refused at the old one. A `[phases.<name>]` that holds only rollout is still read. Rename the table in your skein.toml before you upgrade.
- **doctor says who mends a missing access.** After each finding about a git or runtime login, doctor prints `fix:` and whose it is, and `doctor --json` carries it as `fix`.
- **`skein tui` opens the terminal app.** It takes the whole screen and leaves on q or ctrl+c. Off a terminal it refuses, since there is nothing to draw on.
- **The watch keeps its own log, a file a day, seven kept.** Under launchd or systemd the watch now writes its lines to `watch.log` in the project's state folder itself: a new file starts at midnight, and the six before today's are kept, the oldest removed. The service's own output, a crash trace among it, goes to `watch.crash.log` beside it, and `doctor` names both when the watch is down. A watch installed before this keeps the service's redirect to `watch.log` until `up --apply --watch` installs it again. In a terminal, `up --apply --watch --foreground --log <file>` does the same, and without `--log` the watch prints as before.
- **The release archives carry the view's page.** v0.2.3's archives were built without it, so `skein view` answered "this skein was built without its page". Each release now builds the page and puts it into every binary, and the release checks that the Linux archive's `skein view` serves it before anything is published.
- **The runtime's keys live in `[runtime.claude]`.** `permission_mode`, `cross_session_inbound`, `remote_control`, `chrome` and `plugins` are written under `[runtime.claude]`, at the top of `skein.toml`, a kind's file or an agent's file, and nowhere else. A file that sets one at the old place (`[defaults]`, the top level of a kind's or an agent's file, an `[[agent]]` or `[[kind]]` block) is refused at its line, naming where it goes. Move them when you install this release.
- **A relative XDG folder reads as unset.** skein reads its folders once, as a command starts: an `XDG_STATE_HOME`, `XDG_DATA_HOME` or `XDG_CONFIG_HOME` that is not an absolute path is ignored, as the XDG spec says, and the folder under your home is used, where a relative one used to name a folder under wherever the command ran. On Linux and macOS no folder moves.
- **A roster reads inside a rootless container.** In a Linux user namespace that maps no root, root's folders read as the kernel's overflow account, and skein refused every `skein.toml` and `machine.toml` with "/ is owned by uid:65534". skein now trusts that account on `/` and the folders between `/` and your home, which root owns on the host, and nowhere else: the file, its folder, your home itself and any folder off your home's way are still refused when it owns them, and a folder others may write is refused as before.
- **A few lines of help say it in plain words.** `skein up`, `start`, `release` and `send` say they work inside the checks on a start. What the commands do is unchanged.
- **`[gate] commands` and `[gate] allow_paths` are now `[rules.irreversible]`.** Write `tags = ["bash:git push*"]` and `allow_paths` there; a roster that still sets the old keys is refused, and the gate then holds every push.
- The error machine.toml gives for a `[notify] ntfy` topic on ntfy.sh's public server no longer ends with a citation of a design document.
- The plan names every trust write a start will make in `.claude.json`: not only the folder it starts in, but each added directory and the agent's scratch, before `--apply`.
- When Superset's snapshot does not answer, the refusal now says what `superset status` reports and how to restart the host service, and one command or watch round asks for the snapshot only once.
- A note already held when a `claude -p` session starts is no longer counted as delivered by a wake the session never reads: it stays held and reaches the session when its turn stops.
- `skein plan` and `skein up` read the phase file from its repo before they hold anyone, so a phase that has just changed is not shown as the one a watch cached minutes before. A start held on a cached phase (when the repo cannot be read, or by the watch between fetches) says so and how old it is: "phase paused, as cached 10 min ago, allows no builder".
- When the job hook stops a command that needs a slot, the command it suggests no longer wraps your line in `sh -c`, which Claude Code asks a person about even in bypass mode. It puts `skein job <name> --` in front of each part that needs a slot, in your own line, so a `cd`, a `VAR=value`, a redirect and quoted words stay as you wrote them. Where it can't write such a line, it says in words what to run.
- The push gate refuses a push that would put a roster that does not load on its repo's default branch, with the loader's message. While the live roster does not load, the push that fixes it goes through and every other push stays held.
- `skein check` lists, for each `[jobs]` entry, the package.json scripts and Makefile targets of the agents' repos that its commands catch, as each repo's default branch holds them. It warns of a pattern that catches more than one script, a script two jobs catch, and a gate-like script that no job catches. A repo it cannot read is named, and the check still passes. machine.toml now refuses a `commands` or `except` entry that is not a `Bash(...)` rule, which matched nothing, and names the rule it likely meant.
- **A pull request's CI run wakes who pushed it.** While `up --apply --watch` runs, it reads the open pull requests of every repo the roster names, once every 3 minutes, through gh and only to read. When a CI run on a pull request's head commit ends, the agent that pushed it (the one its head commit's Skein-Agent trailer names, else the one whose branch it is, else the one whose folder has that branch checked out) and that agent's lead each get one note in their inbox with the run's id, the commit and each job's conclusion. A run on a commit the pull request has moved past is told to no one, a run is told once however many rounds see it, and a forge the watch cannot read is said once and tells nothing.
- `skein status` shows an agent that `plan` or `up` queued as queued, with the plan's reason ("queued: cap 4 reached (4 running)"), as the view does, instead of how its last run ended. A restart of a session whose process ended names the launcher that kept it and what it kept, in that launcher's words: "tmux kept its pane: closes the pane", "superset kept its terminal: closes the terminal". It said tmux's pane whatever launcher held the session.
- `skein status` and `skein report` show the disk's free space and what each agent's scratch and tmp take, with the largest items, and `skein prune` takes an agent's old tmp files as it does old scratch.
- `skein job` waits while the disk is below `[disk] available`, saying "disk below floor", and takes its slot once there is room.
- A watch tells the lead of an agent whose `skein job` waits below the disk floor, once while it waits.
- When `pgrep` cannot list the processes, a session start no longer adds a second hold against idle sleep: it starts none, and the start event says why.
- A session sitting idle at its prompt is woken by a held note or a stand-down request even when the system drops the file event: its Stop hook now waits in the background and reads the files itself.
- **`skein doctor` says what each job's globs catch, and warns of a worktree that reaches skein's folders.** doctor lists, as `skein check` does, the scripts each `[jobs.<name>]` catches in the agents' repos, with the same warnings. It also warns when an agent's worktree holds a link to skein's folder or its hooks, or a copy of them, and prints the command that removes it.
- `skein doctor` shows the disk: free space and floor, scratch per agent, and the size of the Go build and module caches, the golangci-lint cache and Playwright's browsers, which every fleet shares and skein never cleans.
- skein proven prints the proof note too, and a release refuses a proof without the long fuzz seconds (fuzz-long=).
- A watch notice that fails to send is tried again after a minute, then after twice as long each time up to half an hour, not on every round.
- `skein job` says who holds a slot whose command is very long, where it showed `pid 0 … unread`. A job with a command too long for the slot's record now starts, and the record says how much of the command was cut.
- A deny rule can say why: `deny = [{ rule = "Bash(gh pr comment*)", why = "comment with gh issue comment <number>" }]`, and a plain string still works. When an agent's Bash line runs a command a deny rule names, skein now refuses it first and says the rule, the file and line it is written on, the command that matched and the why.
- `skein run` starts a throwaway in a folder of its own under the project's agents folder, not in the folder the roster lives in, and stopping it is no longer refused over files that it did not make: a folder skein made for it, in no git repository, has nothing unsaved.
- `skein check` warns when an agent has `idle_timeout = "never"` and no `park_after`: a start that waits for room still parks it, so the warning says so and names the park_after to set.
- `skein job` names each slot's holder and waiter as project/agent with its lead and the roster file that names it, read from the machine's registry and that project's skein.toml, in its text and under "owners" in `--json`; where they can't be read it says the lead is unread, and why. A holder from another project on the same machine was named by its project alone, and a waiter could not tell whose lead to ask. `skein send <project>/<name>` to another project's agent, or a bare name only another project declares, is refused, naming that agent's lead and your own lead to ask, where it said only "no agent called".
- `skein status` says how many calls each deny rule refused each agent today.
- skein's declaration of what Claude can do now says a message sent mid-turn is only partly known to work (G-019) and that a shared MCP server is off (G-032), each with its reason.
- skein keeps a record of each time a job slot is held: the job, the command, who ran it, how long it waited and how long it held the slot. The index counts them per script per night, so you can see what takes your heavy slot. The first run after upgrading makes a new index file, starting as a copy of the old one.
- A machine.toml with `[guards.gui]` holds an agent's call that drives the screen (a computer-use or browser tool, or a shell line that sends keystrokes or clicks) while the screen is locked or a person used the keyboard or pointer in the last `idle`, 60 seconds unless set. `mode = "measure"` lets every call through and records each one it would have held.
- A key skein does not know is now a warning, and `skein check` passes it, unless it is one of the keys that guard what an agent may do: deny, mcp_deny, allow, scope, the [rules] tables and protected_paths in a roster or settings file, and locked, [guards] and [accounts] in machine.toml, where a misspelling is still refused, since a guard left off in silence is the dangerous failure. Every unknown key was refused before, so a file written for a newer skein, or a typo in model, stopped every start as hard as a typo in deny. Each warning names the file, the line and the key it likely meant.
- **`skein doctor --edges` lists every adapter skein links and the outside calls each made.** Per adapter it says whether the roster names it, and from the record of the last week how many calls it made, how many failed, and the last failure. An adapter linked and never called is a row with no calls, and one the roster does not name is greyed.
- Each start now records, on a second line of the agent's config/started file, the names of the flags it passed to claude, such as --session-id, --autocompact, --remote-control and --effort, which Claude does not document with --bg, so a later change in what Claude does with one can be traced to the starts that passed it. Only the names are written, never a value, an id, a path or anything from the environment, and a word that is not a flag's name is refused. A start whose command could not be built no longer records a config it never started with.
- `skein plan` says what Claude is not known to do whole: messaging between sessions is partial (G-019) and a shared MCP server is off (G-032).
- skein send: a note to an agent that shares no chain of command and no [lanes] entry with its sender is still delivered, but the sender sees a warning naming the receiver's lead, and the ledger gains one out-of-chain line to count it. A note inside the chain or a lane has neither. [lanes] is now a key skein.toml takes.
- `plugins_enabled = ["name@marketplace", ...]` in a `[runtime.claude]` block is the plugins a session loads: skein writes each named plugin on and every other plugin Claude knows off in the session's settings, the ones installed in its config home and the ones the home's settings and the worktree's .claude settings name, so a kind no longer pays the context of plugins it never uses. The narrowest level that sets it wins, `[]` turns every one off, and unset leaves the home's own. Where those files can't be read, the start writes no plugin list and says so, and a misspelling of the key is refused.
- **`skein doctor` says which roster owns each folder skein made, and marks the orphans.** Each project's folder in skein's state and in its home is listed with the roster file that owns it and how many agents' folders it holds. A folder no registered roster claims (an agent's folder its roster no longer names, or a folder of agents no project skein knows) is marked with why, so the cleanup list comes from the rosters, not from guesses.
- **`skein status` names the agents that spend the GitHub quota most.** Each agent skein starts now finds skein's own `gh` first on its PATH, a link to skein that counts the call, REST and GraphQL apart, and then runs the real `gh` exactly as asked. `status` lists the three agents of the project with the most calls in the last hour. A call skein cannot count still runs, and says on stderr that it was not counted.
- skein wait: an agent asks to be told once, in its inbox, when a CI run ends that is not a pull request's own: a run by its id (even one that ended before the ask), or the first run on a tag or branch. A running watch reads it, and a forge it cannot read is said and tells nothing.
- **An agent's `gh` is kept to its share of the hour, and never polls.** Through skein's `gh`, a `gh api` read is asked to keep its answer for a minute, so a loop of the same read is answered from `gh`'s own cache. An agent past 500 calls in the last hour is refused, naming the share it reached, and so is any call that waits on GitHub by asking again and again (`gh run watch`, or `--watch` or `--interval` on any command); each refusal is listed in the morning report's refusals. machine.toml's new `[forge]` table sets `share` (0 for no bound) and `cache` (`"0"` for none). A share skein cannot read lets the call run.
- **`skein doctor` warns of a folder two rosters claim, and `remove` and `prune` keep it.** A copy of a roster checked out elsewhere under a registered project's name, or two rosters given one `home`, is one warning naming both roster files and the fix. A project's folder whose owner is no longer in the registry is one warning, with the `skein projects add` line that brings it back. `remove` and `prune` delete nothing of a project's folder in skein's state unless they run from the roster registered under that project's name, and say whose it is.
- `skein plan` and `skein up` print a missing login once, at the top, in the words `skein doctor` uses, and each start it holds back says `see git: acme/shop` instead of repeating it. `skein start` still refuses with the finding itself.
- `skein tui` takes its keys from one table: `?` opens and closes a help overlay that lists the keys the screen takes, and q and ctrl+c still quit.
- **`skein plan` shows each running agent's changed keys.** After a roster edit, plan prints one line per key that differs from what a running agent was started with, such as `builder-2: model vendor-a -> vendor-b, applies at its next start`, and ends with exit 2 as for any other difference. An agent whose config did not change, or that is not running, gets no line, and the dry run still writes nothing.
- `skein doctor` warns of each guard an agent's runtime cannot hold, with the fix (move the agent to a runtime that declares the guard, or accept the gap in the roster) and that nothing is refused. Claude holds every guard, so a roster of Claude agents sees no line.
- The view's Traffic key shows only when the graph draws message lines: with messages on and at least one message in the window. Over a window with no message it is hidden, since it named traffic that was not there.
- `skein adopt` finds an interactive session that has exited, which `claude agents --json` no longer lists, in the config homes' session records, says it has exited, and binds the agent to its conversation and folder, so its next start resumes it. Before, such a session could be adopted only with `--closed` and its full id.
- skein pins the OpenTelemetry Go SDK and the OTLP HTTP exporters at v1.48.0; the binary is the same size (26.9 MB).
- A stand-down request is told to a session once: by the wake when the session is idle, or by blocking its next stop when it is busy, never both. A session woken to stand down is no longer stopped a second time with the same words, and a wake that could not be written leaves the request to be told again.
- `skein doctor` warns on WSL of a state folder or clone on a Windows drive and of systemd off. An unreadable wsl.conf is listed as unread, never as a finding. Nothing is refused and doctor's exit code is as it was.
- `claude_ai_skills = false` in a `[runtime.claude]` block keeps the skills your account syncs from claude.ai out of an agent's session, so a kind no longer pays the context of skills it never uses. skein writes Claude's own `syncClaudeAiSkills = false` in the session's settings, which hides those skills for that session alone and moves nothing. The narrowest level that sets it wins. Unset, or `true`, leaves Claude's own, since Claude honours only false. A misspelling of the key is refused.
- A start whose agent's repo has a hook that cannot run, because a program it needs (a hook manager such as lefthook, or the interpreter its first line names) is not on the session's PATH, tells the agent's lead once, in its inbox: the agent, the repo, the hook and the program. A later start with the same hook says nothing again, and the start goes ahead either way.
- send refuses to wake an on-demand agent for an agent its woken_by does not list, naming who may and exiting 75; a person, and a note to an agent that already runs, are not refused.
- A plain skein start refused by a guard now writes its queued line to the run log with the guard's reason, as skein up does, so status and the log say why it waits; a dry run still writes nothing.
- The redactor also takes out Stripe, npm, PyPI and Google API keys, Azure AD client secrets, a bearer header's token and a URL's password, wherever skein redacts: the view, the spool, the run log and its own log lines.
- `check` now says why `[superset] workspaces = "worktree"` (or an agent's `superset_workspaces = "worktree"`) is refused: Superset has no way to make a workspace on an existing folder, and archiving a worktree workspace removes its folder with any uncommitted work. `clone` and `session` are the final set of Superset layouts, and moving between them stays one step of the plan.
- machine.toml takes an [accounts.scoped] table that maps a model, as the config writes it, to the name of its plan's own weekly window, and the account guard weighs that window for a start on that model. An empty model or window name is refused, naming the key.
- `skein setup --apply` can write Claude's managed settings file, the policy floor, on a machine whose `machine.toml` sets `[floor] write = true`. It is off by default, and without the key setup says what it would write and where. It writes only where you can already write the folder; anywhere else it writes nothing, names the path and leaves it to a person with admin rights. It never asks for sudo.
- A start keeps its configuration version beside its config record: `config/<id>.json` in the agent's state folder, named by a 16-character id over what the agent runs with (its settings, its instruction files by contents, its model and the runtime's version, read once a run). The 12-character record, `started` and SKEIN_CONFIG are as before.
- Only machine.toml can choose the ssh launcher: `[launcher]` with `kind = "ssh"` and the `host` it reaches. A roster, a kind's file or an agent's file that sets `launcher = "ssh"`, or holds a `[launcher]` table, is refused by `check` and by the plan, naming the key and saying it belongs in machine.toml. A misspelled key under machine.toml's `[launcher]` is refused, naming the key it likely meant, not read past.
- A start's configuration version names the roster's commit: `rosterCommit` in `config/<id>.json` is the roster clone's last commit to `skein.toml`, `skein.md`, `kinds/` and `agents/`, read once a run. It says `uncommitted` when one of those files is changed, staged or new since that commit, and `unread` when git could not be read. The id is unchanged: the same roster on another commit is the same version.
- doctor checks the ssh launcher's host where machine.toml chooses ssh: whether it answers, whether its host key is known, and whether skein and tmux are on its PATH, each failure naming the host and the line a person runs to fix it. It asks only `true` and `command -v`, in batch mode with `StrictHostKeyChecking=yes`, so it never accepts a new key and changes nothing. With no ssh launcher chosen doctor prints no ssh line.
- The launcher for a home-server runner is gone from this build. A roster, a kind's file or an agent's file that still names it as its `launcher` is refused by `check`, `plan` and `up` as any launcher skein does not know, naming the ones it has. A table machine.toml still keeps for it is warned of, at its line, and read past: it turns nothing on and blocks no start. `doctor` no longer checks that runner's worktree trust. tmux and Superset host the sessions, and the opt-in ssh launcher is the way to another machine.
- skein no longer writes a source file for the native launcher app or prints its list. The setup flag that wrote that file is an unknown flag now, setup no longer asks about it at a terminal, and `skein status --all` is gone with it (it printed only that app's document). `status --format` takes skein/v1, which is what `--json` prints, and refuses any other name. A source file an earlier skein wrote for the native launcher app stays where it is; delete it if you no longer want it.
- Help for a command that is not built says it is not built yet and no longer names a milestone.
## v0.2.3 (4 December 2026)

- **Each release archive carries the licences of what it links.** The archive holds LICENSE, NOTICE and THIRD_PARTY_NOTICES, written at the release from the modules the binary links; a licence off the allowlist stops the release.
- **A folder skein cannot place is refused, never guessed from its spelling.** When a start, a stop, adopt or the roster check meets a folder it cannot resolve (a loop of links, a folder it may not read, or a `..` over names not made yet), it now says so and leaves things as they are, instead of reading the path as written and possibly writing somewhere a link later points.
- **A worktree add refuses a main clone whose config names a program.** Before skein adds an agent's worktree it reads the main clone's own config, and its worktree's, and refuses one that sets a filter driver, a merge driver, a credential helper or a hook of git's config, naming the key: an agent that wrote one there would have had it run on the next start. A fetch now also refuses a clone's own url.<base>.insteadOf, an http proxy or any credential key.
- **A fresh clone's push runs the hooks its repo holds.** skein arms each repo's git hooks in the clones it makes, from origin's default branch: a folder of the repo, or the one `[repos."owner/name"] hooks` in skein.toml names. A hook manager is read, never installed, and `none` turns it off. `check` and `doctor` are red, naming the agents, for a clone whose pushes run none of its hooks.
- **The skein.toml that `skein init` writes points at the README.** Its first line named a design page that is not shipped; it now names the README's "How it works" section.
- **Every git skein runs is held to what it was asked to do.** A read of an agent's worktree, a fetch, a clone, a worktree add and the roster clone's fast-forward take none of the GIT_ variables skein was started with, and run no program a repository's config names: no hook, filter, pager or fsmonitor. A fetch or clone logs in with the account's own credential helpers alone.
- **skein job says when it could not set TMPDIR back, or let go of a slot it could not record.** A run whose TMPDIR could not be restored after it ended, or a slot whose release failed after its holder could not be written, now names that error beside the run's own instead of dropping it. The rest is lint debt in the core packages, with no change to what skein does.
- **`skein job stop` ends your own run.** From an agent's session it stops that agent's own heavy-job runs at once and refuses another agent's, naming whose it is; from a terminal it lists the runs it would stop, and `--apply` stops them. Not new in v0.2.3: it came earlier and no entry said so.
- **A `[jobs]` entry in machine.toml can leave commands out with `except`.** A command an `except` pattern matches takes no slot of that job, even where its `commands` match. Also not new in v0.2.3.
- **Two launcher messages no longer end in a ticket id.** The claude launcher's word for the sessions it holds outside skein, and the Superset layouts' cost lines in doctor and plan, now end where their sentence does, without an internal reference a person running skein could not follow.
- **The home-server runner's workspace warning ends where its sentence does.** When a project has no home-server runner workspace of its name, plan and doctor say so without an internal ticket reference a person running skein could not follow.
- **skein builds for Windows again.** The heavy-job slots take their lock and `skein down` ends a watch on Windows as well as on Unix; the build check now builds and vets windows on amd64 and arm64, so a Unix-only call cannot slip back in.
- **Sizes are labelled in the units skein counts them in.** skein has always counted memory and disk in powers of 1024 and labelled them MB and GB. They now read MiB and GiB, as in "64 GiB" and "150 MiB short of the 6G floor", in plan, doctor, capacity, adopt and prune. A figure of 10 GiB or more drops its decimal: "44.2 GB" reads "44 GiB". A tiny transcript reads as its bytes ("3 B") where it used to round up to "1 KB". machine.toml reads sizes as before: 64G, 64GB and 64GiB are the same figure.
- **Each archive's THIRD_PARTY_NOTICES carries every notice and licence file of the modules skein links**, not only the one licence per module it held before. A NOTICE file that Apache-2.0 asks a redistribution to carry, and the second licence of a module under two, are now in it.
- **The view's capacity plan says when the project registry cannot be read.** A registry refused or unreadable left the plan with no roles and no reason; it now lists the roles as unread, with the error.
- **The watch's login service goes through go-proc/service.** `up --apply --watch` installs the watch, `down --apply` removes it, and a restart after an install kickstarts it once more where macOS's code signing refused the first spawn, all through one library that speaks launchd's commands. `skein doctor` gives the watch's unit as not installed, stopped, running or failed, with a failed one's reason. The plist and the view's socket agent are as before.
- **A stopped hatch run ends with everything it started.** When skein stops `hatch hook arm` or `hatch hook armed`, because it reached its minute or its command was cancelled, every process hatch started ends with it. Before, only hatch was ended, and on Windows the stop itself failed and skein waited five seconds first.
- **The push gate holds every shell tool.** A push through Monitor is held exactly like one through Bash, and a PowerShell command is refused by name in every phase, since skein cannot read one yet: run it through Bash.
- **A roster or machine.toml another account can write is refused.** skein names the file and gives the fix as commands. A group that is the account's own still counts as the account, including one that systemd's userdb answers for, so a stock Debian or Ubuntu home at umask 002 reads its own files.
## v0.2.2 (30 November 2026)

A fix for notes that stopped reaching idle agents on a busy machine, and a fix to the release page.
Install it and restart each project's watch (`skein down`, then `skein up --apply --watch`): the
fix runs in the watch.

- **A note reaches an idle agent even while the round lock is busy.** A watch holds the project's
  round lock while it plans, and on a loaded machine planning took minutes, one round after
  another. `skein send` and `skein release` wait only 5 seconds for that lock, so on 30 November
  they failed for hours with "another command holds the round lock". The note waited in the inbox,
  and a running idle agent never got it. Now, each time a round lets go of the lock, the watch
  prompts the session of every running idle agent that has notes waiting, with no lock needed. An
  agent you are focused on is left alone. A note an idle agent missed now arrives within one round.
- **A release shows its notes.** GoReleaser ignored the release-notes file while its own changelog
  was switched off, so v0.1.9 to v0.1.11 were published with an empty page. The setting is gone,
  and a test keeps it from coming back.

Still open: a session started without skein's hook can't be prompted this way.

## v0.2.1 (30 November 2026)

Three fixes to how a release is made, then fixes for a fleet that runs unattended: notes reach a
session that missed its file event, a stop says truthfully what happened, a start no longer stops at
a dialog, and the disk has a floor. Three security fixes close ways a planted file or a compound
line got past skein. Install it and the hooks
run it at once. What a start sets up (the trust of added folders, the agent's own TMPDIR) applies
from each agent's next start.

**How a release is made**

- **The release guard names main in full.** It used to ask git for `origin/main`, and git reads that
  as a tag of the same name before it reads the branch. A checkout that fetches every tag holds
  whatever a person pushed, so a tag called `origin/main` could stand in for main and a `vX.Y.Z` tag
  on a commit that was never on main was let through, with an ambiguity warning nobody reads. The
  guard now reads `refs/remotes/origin/main`, which is only the branch, and refuses that tag.
- **The release job keeps no token in git.** The job's checkout left its `contents: write` token in the
  git config while the tests ran code from the tag, and its Go setup built with a cache. Neither is
  so now: the checkout keeps no credential, the build takes no cache, and the step that used to fetch
  main checks that `refs/remotes/origin/main` is there and says by name when it is not. The
  release job is the one place a build runs with write rights, so what it builds comes from the tag
  alone.
- **A push with no Go-tier proof is checked in full.** The pre-push hook skips `make check` only for a
  tree that `skein proven` vouches for, and `scripts/check-linux` refuses a tag for a tree without
  that proof. A test now drives both together: a tree with its proof line skips the check, and a
  tree with the line removed or later failed gets the full check. A proof that is missing or failed
  is never read as proven, so a change to either side can no longer open the gate unseen.
- **It carries v0.1.11's `hold_awake`.** v0.1.11 was cut from v0.1.10 and merged into main, so
  `hold_awake = "while-working"` in `machine.toml` works here as it does there.

**Notes and stand-downs**

- **A session's Stop delivers the notes its FileChanged missed.** A note's only wake was Claude's
  FileChanged, which rides the OS's file events. On 29 November the Mac's fseventsd, at 13 GB and a
  full core, dropped about four in ten, and notes waited in sessions that were running and working.
  Now the Stop hook, which still fires, blocks the stop with whatever is held for the session, once:
  it takes the notes, so the next stop goes through.
- **Status says a running agent has notes held.** It reads `running, 2 notes held for 25m` ahead of
  each note's own line, so an agent that is up is no longer read as down.
- **A note held for a working agent raises nothing.** One still held once the agent is idle raises
  exactly one notice, posted quiet, so it blocks nothing.
- **`send` returns once its note is posted.** It waits at most 5 seconds for a round lock another
  command holds, where it used to wait without end.
- **A stand-down left unread is said in status's words.** `send`, `doctor` and the view give its age
  and the key that clears it.
- **A stop whose session ended during the wait says so.** A session closed by hand or crashed while
  `stop` waited was rightly not retired, but the stop still printed and recorded "stood down clean"
  beside "not stood down". It now says "its session ended during the wait, before it stood down", on
  screen and in the ledger.
- **An engineer that holds an open ticket, or whose lead is working, is not stood down for idle.**
  Nor is one whose ticket can't be read.

**Starts and the machine**

- **The folders a start adds are trusted before Claude starts.** A fresh start stopped at Claude's
  "Adding a new directory" prompt for the roster clone and the agent's scratch. The start now sets
  that folder's trust once, before the launcher starts the session, and the ledger names each folder.
- **A start is queued while the disk is below its floor.** A start checks the disk between memory and the
  account: below `[disk] available` in `machine.toml` (20G when unset, 0 turns it off), read as free
  space on the state volume, a start is queued with `disk below floor`, and a disk that can't be read
  refuses it.
- **`skein prune`** removes a roster agent's scratch untouched for `[disk] scratch_days` (7 when
  unset) and the folders of agents no roster names. It never removes anything with a change not
  committed or a commit no remote holds, never touches a live agent's folder, and says why it kept
  each thing it kept. It is a dry run until `--apply`, and it runs on `skein remove` and on a clean
  stop too.
- **Each agent gets its own TMPDIR** beside its scratch, so its temp files are counted with it and
  pruned with it.
- **A heavy-job slot whose holder is gone is free.** A slot whose recorded pid and process group are
  both gone reads free and is taken by the next waiter, where a stray copy of its lock used to hold it
  with nobody running the job.
- **The job hook matches the words the shell runs.** A heavy-job rule no longer holds a command that
  only quotes a heavy one, such as a `skein send` whose text names `go test -race`.

**Security**

- **The copy of ignored files into a new worktree cannot leave either folder through a link.** A link
  planted in the new worktree could make skein write a file outside it, and a link among the ignored
  files could make skein read a file outside the main clone and hand it to the agent. Each side is now
  held to its own folder: a path that leaves it is refused, naming the path and the side.
- **A FIFO at a git hook's path is unreadable, not a hang.** One planted file in `.git/hooks` hung the
  watch. The hook is now opened without waiting and anything but a regular file is reported as
  unreadable.
- **A `git push` inside a compound command is held.** The push gate read `{ git push; }`, `if ...;
  then git push; fi`, `!`, a function body and a loop as commands named `{`, `then` and so on, and the
  push went through. Such a line is now held by the first rule whose words appear in it. A compound
  line that only quotes `git push` is held too, until a real parse replaces this stop-gap.

## v0.1.11 (2 November 2026)

One addition on top of v0.1.10, for a Mac that sleeps when idle. Nothing changes unless
`machine.toml` asks for it. After installing, sessions started from then on pick it up.

- **A Mac can be kept awake while agents work.** `hold_awake = "while-working"` in
  `machine.toml` holds the Mac from idle sleep while any session skein started on it runs: each
  session's start holds `caffeinate -i -w` on its own claude process, so the hold ends when the
  session is parked, stopped or ends, and the Mac sleeps on its own timer once none runs. The
  default, `"off"`, holds nothing; a value skein does not know is refused by name. A machine.toml
  with the key is refused by v0.1.10 and earlier, as any key they do not know.

## v0.1.10 (31 October 2026)

A fix for accounts on a plan with no five-hour window. After installing, restart the watch so it
runs the new binary, as for v0.1.9.

- **An account with only a weekly window starts.** cswap writes no five-hour reading for a plan
  that has none, and skein read that as "the reading holds one window only" and queued every
  start on the account, `--past-limit` included. Such a reading now counts as having no session
  window: the plan says "has room (no five-hour window)", and the weekly check and the reserve
  apply as before. A reading with neither window, or with the five-hour window alone, still
  refuses as unread.

## v0.1.9 (30 October 2026)

This release brings a licence per start. An agent's account used to be whatever the
roster pinned or cswap had active; now one start can name its own, the plan says what a move to
another licence costs, and a conversation follows a move a person chose. Nothing changes by
default for a project that pins no account. After installing, restart the watch so it runs the
new binary: under launchd, run `skein up --apply --watch` from the new skein, and a foreground
watch is stopped where it runs and started again.

- **`--account` names one start's licence.** `skein start`, `run` and `up` take `--account
  <label|auto>`. It replaces whatever the roster pins, `auto` included, and the plan names the
  home before anything starts. A label that matches no home refuses (exit 75), and so does an
  agent giving the flag. A plain start keeps the account until a completed `stop` or `remove`;
  a start held in the queue keeps it in its run-log line. `up --account --watch` needs
  `--foreground`.
- **The binding records the licence.** A session's binding now holds `home`, `account` and
  `account_by` (`roster` or `command`), so a change of licence can be seen. A binding written
  before this has none of the three and reads as unread, never as the default home, and a
  restart from one resumes as it did. `park`, the idle sleep and a watch restart keep
  `account_by`; a completed `stop` or `remove` makes it `roster`. `config show` says `work
  (from the command)` while a command chose the account.
- **A conversation follows a move a person chose.** When a start's home is not the one its
  binding was started in, and the account came from `--account` or from an `account` pinned in
  the roster, the start resumes the conversation in the new home. When the account is `auto` or
  unset, skein moved it on its own and the start is fresh, with the plan saying why. That one
  is a change from the old resume; `account_resume = true` (in `[defaults]`, a kind's file or
  an agent's; false unless set) makes an auto move resume too. A resume goes by id where the
  new home holds the transcript and by the binding's own path where it does not. The live check
  of a conversation moved between two logins is in: it resumed
  by id and by path, appended to the one transcript, kept an earlier thinking block, and met no
  refusal and no memory prompt.
- **The plan and doctor say what another licence costs.** A move names its transcript's size
  and that the first turn on the new home is not cached. A home with no `agents/` or no hooks
  where the default has them is warned of, by name and count only, and `skein doctor` reports
  a home carrying `policy-limits.json` by the file's name, never its contents. Nothing is
  written to any home. The view reads `cleanupPeriodDays` from the agent's own home.
- **The home-server runner and `claude --bg` refuse another licence.** Neither carries the account, so a plan
  that pins an agent to any home but the default on either refuses instead of starting it on
  the wrong one.
- **`--past-limit` starts past a full account for one command.** For a critical fix, `start`,
  `run` and `up` take `--past-limit`, and an account at its reserve passes for that command
  alone. The other guards, and an account that could not be read, are not lifted. The plan says
  `past it by --past-limit`, or `--past-limit lifted nothing` where it changed nothing, and the
  run log carries `past_limit`. An agent may not give it (exit 75), nothing stores it, and `up
  --past-limit` covers the first round, not the watch's later ones. A held start is released
  with `skein start NAME --past-limit --apply`.
- **One account value per start.** The plan, both account guards and the start read the same
  value, chosen once per agent per round, so they can no longer disagree.
- **The release names its tag and checks what it published.** The workflow sets
  `GORELEASER_CURRENT_TAG` to the tag it was asked for, which matters when two tags sit on one
  commit, and a last step fails the run if the release is missing, has the wrong draft state,
  or lacks its five assets.
- **The git-login test holds under a long TMPDIR.** It makes its repos under a short folder of
  its own, and reads git's could-not-ask words from all of stderr, not the 200 bytes kept.
- **A push to main refuses a register row still holding `PR_LINK`.** The pre-push hook names
  each row; a branch push with the placeholder still passes.
- **The README is corrected.** It says the home-server runner starts, resumes and stops through its tasks API
  (a VM, or the host only with `allow_host`) and that `claude --bg` runs nothing, and the
  install steps take a `VERSION` variable instead of naming a release.

## v0.1.8 (29 October 2026)

Everything in v0.1.7 ships here, as v0.1.7 itself was never published, so from v0.1.6 read
its entry below as well: its notes on `[skein] path` and on restarting a launchd watch hold
for this release. Beyond it, status and a stop read a session that has ended for what it
is, a message to a focused agent by its socket keeps to the focus, every plan that starts
an agent names the trust it writes, and the guards that compare folders read them by their
real paths, as a Mac's /var is /private/var. After installing, restart the watch so it runs
the new binary: under launchd, run `skein up --apply --watch` from the new skein, and a
foreground watch is stopped where it runs and started again.

- **A session that has ended is no second session.** Claude keeps a session's record after
  its process is killed or crashes, and an agent with such a record beside its live one read
  as unknown, "2 sessions match this agent". Now, where more than one reading matches an
  agent, the ones whose process is gone are left out first. status, the view and a stop
  read it the same way.
- **Every plan that starts an agent names the trust it writes.** `start`, `run`, `release`,
  `send` and `team` now say, as `plan` and `up` did, that `--apply` trusts the folder first,
  and name the key and the file: `projects["<root>"].hasTrustDialogAccepted in
  ~/.claude.json`. A restart after a roster change places its start as `start` does, so it
  makes the writes its home needs and names them.
- **A focus is read from the command Claude resolved.** `/skein:focus 1h` is read by its
  qualified name from the expanded prompt, from any source, and its answer reaches the
  agent's context. A short `/focus` is not taken as skein's, since it may be another
  plugin's: skein's own skill says the focus is not set and how to set it.
- **A message to a focused agent by its socket keeps to the focus.** A teammate's message
  addressed to a running agent's socket, a lead's usual address, cut into the operator's
  talk. It is now held while the operator is focused on that agent, as a message by name
  is. A message from a session skein did not start can't be held, so one that arrives
  during a focus is logged as unheld.
- **Folders are compared by their real paths.** On a Mac, where TMPDIR is under /var, a link
  to /private/var, the watch could fast-forward a roster clone that held an agent's folder
  not made yet. Every guard that compares folders now follows their links first: the
  roster clone's, the session match, the launcher's and adopt's. `make linked-tmp` runs the
  tests with TMPDIR through a link, and `make verify` and `make release` run it.
- **doctor reads Claude 2.1.312 as tested.** Claude 2.1.312's session list was read on a
  live machine and has the shape skein reads, so doctor no longer notes it as a version
  skein has not read. A version past it is still named.
- **The acceptance tests read no host git config.** git under a test's run had the
  system's config, and a host's `insteadOf` for github.com could send a test's clone
  there. Each run now has git's global config in its own temp folder and none of the
  system's.
- **A release's Linux tests finish.** In the release workflow, the repo tests' make dry
  runs found the test binary on PATH as skein and ran the whole package again under each
  one, so v0.1.7's release timed out. They no longer find it, and the release's tests run
  with the 12 minute budget the landers use.

## v0.1.7 (29 October 2026)

Tagged and never published: its release's tests hung on the release runner, so
no build of v0.1.7 was made. Everything in it ships in v0.1.8.

Only the installed skein now writes the machine's plugin and loads the launchd watch, and a
watch that runs another skein says so. The Superset launcher keeps what it can't be sure of,
the roster's clone is kept in step with its origin, and doctor names more of what is wrong.
After installing, restart the watch so it runs the new binary. Under launchd, run
`skein up --apply --watch` from the new skein: it runs the watch again, and if code signing
refuses that spawn, runs it once more. By hand, run `launchctl kickstart -k
gui/$(id -u)/<the watch's label>`, then `launchctl print gui/$(id -u)/<the watch's label>`; if
its state is not running and its last exit reason is `OS_REASON_CODESIGNING`, run
`launchctl kickstart gui/$(id -u)/<the watch's label>` once more, without `-k`, and read it
again. A foreground watch is stopped where it runs and started again.

- **The machine's plugin names the installed skein.** Starting an agent from a build of a
  branch or a test candidate no longer repoints every agent's hooks on the machine at that
  build. The installed skein is the one machine.toml's new `[skein] path` names, else the
  `skein` first on PATH, else the one the plugin already runs. Any other binary writes a
  plugin of its own for the agents it starts, and its plan says so. A `[skein] path` that
  names a file that does not run is refused, and nothing is written. doctor names the
  installed skein and a plugin that runs another.
- **Set `[skein] path` only after installing v0.1.7.** v0.1.6 and older refuse a machine.toml
  with a `[skein]` table. Without the key, the first `skein` on PATH counts as installed, so
  set it on a machine where another skein can come earlier on PATH.
- **Only the installed skein loads the launchd watch.** Another binary's
  `up --apply --watch` is refused, naming the installed skein, and its dry run says so first.
  `--watch-binary=this` runs it all the same, and says so. doctor names a loaded watch that
  runs another binary.
- **A watch that is not the installed skein says so.** A foreground watch keeps the binary
  it started with, so after an upgrade it says once that it runs another skein, or that its
  binary changed since it started, with the step that restarts it. status and doctor name
  such a watch by its pid and both builds. `up --apply --watch` runs a launchd watch again
  when it runs another build, an untarred release included.
- **A stop asks the session that runs, and ends within its bound.** A stand-down, a stop's
  or the watch's, now asks the session whose process runs in the agent, not only the one its
  record names: one resumed by hand is said, asked, and recorded from then on. Two sessions
  running are said, never guessed between. A session in the agent's folder that skein did not
  start, a person's own, is named and never asked or closed through. A request no hook has
  read in 2 minutes ends the stop with 75, naming the session it asked, its pid and state,
  and what the worktree holds unsaved, so a stop on a session that loads no skein hook no
  longer hangs. Nothing is closed, and the request stays.
- **A queued `start --fresh` starts fresh.** A fresh start the memory floor or the cap
  queued was started later as a resume, by the watch or a later `up`. Its queue line now
  says fresh, and the start that finds room starts it fresh. A queue line an older skein
  wrote is still read as a resume.
- **A watch launchd refused for code signing is named.** On macOS the first spawn after
  `kickstart -k` can be refused by code signing although the binary is valid. skein reads
  the job back and runs it once more, and doctor names a watch left so, with the one command
  that starts it.
- **The roster's clone is kept in step with its origin.** A roster clone behind its origin
  ran a stale roster and said nothing. status, doctor and check now name it, and the watch
  fast-forwards a clean one, leaving one with work of its own as it is.
- **Superset keeps what it can't be sure of.** A workspace whose session skein reads as
  running is never archived, even when Superset lists no terminal for it. One empty listing
  no longer forgets the record of a workspace: the record is marked unseen and forgotten only
  if a later run still doesn't find it, and doctor names it. A setup that could not read
  Superset ends refused, never "the machine is ready", and a workspace skein leaves says
  "kept <name>: …, so it is left for a person".
- **doctor names the file that does not load.** When machine.toml fails to load, doctor
  says so, not skein.toml.
- **The README leads with the checksummed release.** It downloads one archive and its
  checksums, checks it on macOS or Linux, and installs it in one rename.
- **make secrets brings its own gitleaks.** It installs the pinned version into the clone's
  `.tools/bin`, so the check passes on a machine whose gitleaks has no version stamp.
- **The tests inherit nothing of whoever runs them.** A push no longer fails tests because
  the person or agent pushing has SKEIN_ variables, a `git -c` setting or a TMPDIR under
  HOME, and two timing tests that failed under load no longer do.
- **Going back to v0.1.6.** v0.1.6 reads the refusal mark this release writes as unmarked,
  so after a downgrade the next stop asks again a stand-down it had already been refused.

## v0.1.6 (29 October 2026)

A project now chooses how skein lays out its agents' Superset workspaces, and moves a fleet
from one layout to another with one config line and one command. Workspaces skein made for
agents that have left the roster are archived. `skein setup --apply` can now archive Superset
workspaces, and its plan names each one first. After installing, restart a watch that runs
under launchd so it uses the new binary, for example
`launchctl kickstart -k gui/$(id -u)/<the watch's label>`: a watch keeps running the binary
it started with.

- **`[superset] workspaces` sets the layout.** It is `"clone"`, the default and the layout
  every agent had before, or `"session"`. An agent can set its own with
  `superset_workspaces`. `"worktree"` is refused by `skein check`.
- **The session layout costs Superset no git.** Each agent gets a workspace with no project
  under Superset's SESSIONS group, tagged `skein:<project>`, with its terminal in the agent's
  own folder. Superset checks git once per repo, and a session workspace has none to check.
- **A fleet moves in one step.** Change the key, then run
  `skein setup --project <name> --apply`, or `skein up --apply`. An idle agent's old workspace
  is archived at once, and a clone workspace's checkout stays on disk. A running agent is
  left alone, and its old workspace is archived at its next start. The plan names every
  archive first. Moving back is the same step. A worktree workspace is never archived.
- **A running agent is one whose terminal Superset lists.** A Claude session started in a
  skein workspace some other way may not be listed, so a move can archive its workspace.
  Read the plan's archive lines before `--apply`.
- **Workspaces of agents no longer in the roster are archived.** `skein setup --apply` and
  `skein remove --apply` archive the workspaces skein made for agents that have left the
  roster. A workspace that carries skein's tag and that skein did not make is named and
  kept.
- **`skein doctor` shows each layout and its cost.** It lists the roster's agents by layout,
  with what each layout costs Superset's host in git, and names any workspace left behind by
  an agent no longer in the roster.

## v0.1.5 (29 October 2026)

An agent started before v0.1.3 no longer stops every other agent in its project from
starting. A roster needs no change and machine.toml gains nothing. After installing, restart
a watch that runs under launchd so it uses the new binary, for example
`launchctl kickstart -k gui/$(id -u)/<the watch's label>`: a watch keeps running the binary
it started with.

- **A start is no longer refused because another agent's record has no folder.** Before, while
  any live agent's record predated the recording of folders (every agent started before
  v0.1.3), every start in that project was refused with "started before its folder was
  recorded", whatever folder the start was for, so the orchestrator could not start beside
  one old session.
- **The old record's folder is now read from the roster.** It is the folder a start of that
  agent would use, the same one skein computes today. Only when the roster gives none, and
  only for a workspace of the worktree type, is the path Superset holds for the workspace used.
  A local workspace's path is the project's own checkout, not where the session runs, so it is
  never used.
- **Nothing is written back to the record.** The record gets its true folder at the agent's
  next start.
- **If neither gives a folder, the start is still refused, and says why.** The message names
  the agent and the reason: the roster has no folder for it, its workspace is a local one,
  Superset's list of workspaces does not hold it, its worktree workspace has no path, or the
  list could not be read.
- **Two agents whose folders are the same still can't run at once.** That is as before, and
  now holds for an old record too. A resume goes through the same check as a start.

## v0.1.4 (29 October 2026)

skein can now run an agent on another machine through the home-server runner, and the talk window no longer
opens by itself. A roster needs no change. To use the home-server runner, machine.toml gains a table for the runner
section. After installing, type `/skein:focus` in an agent's session to keep its notes held
while you talk to it: nothing holds them for you any more.

- **The home-server runner starts, resumes, closes and reads agents from the roster alone.** A roster entry
  with `launcher` set to the home-server runner is the whole act: no folder or session is made by hand and
  nothing is cloned or created on this machine. `skein up` starts the agent in a home-server runner
  workspace, labelled for its project and name, with parking left to skein. A parked agent
  is resumed with its conversation kept, never started over, and an agent the home-server runner holds
  nothing of is never started in its name. skein touches only the sessions that carry its
  own labels.
- **The runner's `url` in machine.toml** is the address of the home-server runner, an https address with a host
  and nothing else. A user, password, query or fragment, a plain-http address or a typo in
  the section is refused by name when machine.toml is read. skein holds no credential for
  the home-server runner and never writes machine.toml.
- **skein runs only in a virtual machine workspace, never on the machine itself.** A host
  workspace, a backend that can't be read and a task that names no workspace are refused by
  name, `up` exits 69 and nothing is sent. Only you can turn this off, with the runner's
  `allow_host = true` in machine.toml (false by default, and a value that isn't true or
  false is refused). With it on, the plan, `up` and `doctor` say on every run that the host
  is allowed by that key, and a backend that can't be read is still refused.
- **doctor and the plan name the caller and what's wrong.** `doctor` says what stands
  between this machine and the home-server runner in the home-server runner's own words: a device with no grant, an
  address that doesn't answer, no workspace for the project, or the host itself. It names
  the caller skein acts as, with its limits when the home-server runner gives them, and `--json` carries
  it. The plan states the caller once whenever it plans a start. Neither writes anything.
- **The talk window opens only when you open it.** Type `/skein:focus` in an agent's own
  session (or `/skein:focus 1h`, `/skein:focus 45m`, up to 8h) and end it with
  `/skein:unfocus` or by letting it run out. Nothing else opens it any more. Before, skein's
  own start brief and a background task's notice opened it and held a lead's notes for 30
  minutes, though you had typed nothing. While you are focused, held notes, parks and stops
  wait as before and `status` says `with you since 10:52Z until 11:22Z`. `/skein:unfocus`
  delivers what was held at once.
- **`[talk] window` is now the length of a bare `/skein:focus`** (30m by default). `"never"`
  turns focus off. A length that isn't one (`soon`, `30`, `0m`, `1h 30m`) is reported back
  and opens nothing, and a length over 8h, typed or set as `[talk] window`, is refused with
  the reason instead of cut to 8h.

## v0.1.3 (28 October 2026)

A roster now runs with no setup step for a person, and skein says so when it holds a start
back or an agent goes quiet. A roster may add some new optional keys (`idle_notice_after`,
`standdown_unread_after`, `held_note_ttl`, `[talk] window` and `[gate] land_requires`) but
none is needed. One machine.toml key changes: `[guards] account_threshold` is replaced by
`account_reserve`.

- **A start makes everything the agent needs, with no step for a person,** under tmux and
  Superset. The first start that needs a repo clones it with the git login already on the
  machine, adds the agent's folder as a git worktree on `skein/<name>`, and copies in the
  ignored files the repo's `.worktreeinclude` names (an `.env`, say), never over a file
  that is there. The plan names each step first and a dry run writes nothing. A failed
  step holds only that start. A folder skein didn't make blocks its start and is never
  written into. `setup` no longer prints git lines.
- **Claude's first dialogs no longer wait for a person.** `--apply` records the trust of a
  repo's main clone in the agent's Claude home before the start that would sit at the
  dialog, once per clone, and changes nothing else in the file. For bypass permissions it
  records the acceptance once per home, and only on a Claude version skein has tested
  (2.1.312); on another version it writes nothing, says so in the plan, doctor and the
  start's line, and the start goes ahead. A home with no `.claude.json` reads as not
  trusted, the same as an empty one, and a file holding `null` is refused by name in the
  dry run as it is in the apply. A dry run, `doctor` and `status` write nothing.
- **Superset archives an agent's workspace only after a clean, pushed stand-down.** An
  agent that is dirty, has unpushed commits or never stood down is not archived, and the
  refusal says which. A second agent is refused in a folder another live agent already
  runs in, naming that agent. A stop whose session ended while it waited now closes with
  the handle it began with, instead of failing and leaving the agent held.
- **doctor reads each roster repo's git access, and `up` exits 69 when a start is
  blocked.** A missing git login is one finding with who it blocks, where the login is
  set and git's own words, with any token left out. The plan folds blocked starts that
  share it into one line and plans no clone for them. A repo that can't be asked counts
  as blocked, and doctor exits 69 for it.
- **After a reboot, agents a crash killed restart.** An on-demand agent whose pane the
  host's reboot left dead is restarted, resuming where `resume_max` allows, instead of
  being put to sleep. The plan says the host rebooted, when, and that no end was
  recorded. An unreadable boot time keeps the old sleep and says it was unread.
- **Idle notices.** With `idle_notice_after` set, a lead idle at its prompt while its team
  is parked, asleep or idle (or has notes held) is told to the agent it reports to, and so
  is an engineer idle with nothing waiting. Once per idle spell, and unset tells no one.
- **An unread stand-down no longer blocks park forever.** An idle agent takes no turn, so
  it never read the request. Past `standdown_unread_after` (10m by default, `"never"`
  keeps the block) a park goes ahead, says the request went unread and for how long, and
  keeps the conversation and worktree. `status` shows a pending request with its age.
- **An optional verdict gate on landing.** A push to the default branch is read for its
  tree and checked against the E2E verdicts. With no verdict the push goes through and
  the gate records it. With `[gate] land_requires = "verdict"` it is denied, naming the
  nearest commit that has one. A push the gate can't read counts as having no verdict.
- **A held note is no longer lost in silence.** The sender and the agent's lead are told
  when a note waits past `held_after`. `skein send NAME --held` lists held notes and
  `--withdraw ID --apply` takes one back. A newer note to the same ticket replaces it, and
  one is dropped when its ticket closes or changes milestone, or after `held_note_ttl`
  (12h by default). Every drop is logged with its reason and the sender is told.
- **An agent you are talking to is left alone.** While your own turn is inside `[talk]
  window` (30m by default, `"never"` turns it off), its timeouts and parks leave it, and
  a park, stop or note from another agent waits or exits 75. `status` says `with you
  since 10:52Z, until 11:22Z`. Nothing is dropped.
- **The account guard holds a start only when every account is at the reserve.**
  `[guards] account_reserve` (95 by default) replaces `account_threshold`, which a
  machine.toml can no longer set. The hold names the window and the date its limit resets.
- **A session held outside skein is called held, not queued.** The plan, `status` and the
  watch name the other process and its pid, and the watch tells the lead and you once.
  The brief now tells agents to send through `skein send` first.
- **Times skein says are UTC with a Z,** and the watch's round line carries its date.
- **A wait with no session yet is dated from this start,** not from an earlier session's
  last event.
- **A close keeps the links of the session's last answer** in the run log, once each, at
  most 20. The answer's words are never kept.
- **An outside session's panel opens in the view** and offers no start for it. A push that
  only deletes branches or tags runs no gate.
- **Underneath:** one gathering of what status and the view read (the second move to a layered
  layout), the register as one file per row so parallel branches don't conflict, the
  view's gate holding files to 300 lines with no `any` and no raw pixel sizes, its
  component rules and axe checks, the Linux pictures kept in step with the Mac's, the
  tests reading the machine file they are given, a roster's common phrase no longer
  tripping the repo-name guard in a research note, and designs 011 and 012 written down.

## v0.1.2 (26 October 2026)

Fixes for a fleet's second day, and a release now builds itself. Nothing to change in a
roster.

- **`skein stop` takes several names,** and `--all` leaves out the agent that runs it, so
  a lead can stop its team from its own session.
- **A message to a sleeping agent isn't lost on its wake.** The inbox moves on only after
  the hook has written the wake (a stopgap; the full fix is v0.2.1).
- **status and park read a woken agent as it is,** not as unknown until Claude exits, and
  an agent's context is read from its own session, not the newest one in a shared folder.
- **plan counts what a stop holds down.** Agents that `up --apply` will start again are
  counted as starts, not "0 to start".
- **A pushed branch runs the fast checks.** The pre-push hook runs the full `make check`
  only for main and release tags, and skips it for a tree already proven.
- **Releases build in GitHub Actions** from a pushed `v*` tag. A guard refuses a tag that
  isn't an annotated `vX.Y.Z` on main with an entry here, and the Linux tests run at the
  tag before anything is published. Ordinary pushes run no CI.
- **The guard against private names reads every repo a roster names,** and the demo world and its reference
  name only made-up repos and folders.
- **Underneath:** the view's transcript reads from the index (schema 2.1), the index's
  tests fit their race budget, the heavy-job guard matches each part of a command chain,
  the browser tests run on their own state folder and clean it up, and the view's fonts
  are bundled.

## v0.1.1 (26 October 2026)

Fixes for what a fleet ran into on its first nights. Nothing to change in a roster.

- **A long message to a sleeping agent arrives whole.** A held message over the note limit
  was cut at 1,000 characters and the rest lost. It's now kept in full beside the inbox,
  and the note points to it. The sender is told where it went.
- **No false stall notices.** An instruction answered in text, with a turn end, no longer
  reads as a stall, and neither does a turn with background tasks running. A notice that
  does fire says what it saw.
- **The watch stops re-closing agents that are gone.** An exited agent that was already
  closed was closed again every round, and each round's write woke the next, so
  `runs.jsonl` grew without end. It's now left alone.
- **A stale lock on another branch no longer holds every start.** Reading the phase
  fetches only the default branch, not every ref.
- **A failed clone fetch is said.** status, doctor and the brief name a project clone that
  can't fetch. doctor's line for a stale lock under `refs/` moves it out of the ref tree,
  so following it no longer breaks the next fetch.
- **No notify channel is said.** plan and doctor warn when `machine.toml` sets no
  `[notify]`, instead of every notice to the operator failing silently.
- **A wait is named by what the hook saw.** A notice no longer says "dialog open" for an
  agent idle at its prompt. It names the prompt, a permission request with its tool, or a
  question.
- **The board's labels are as wide on Linux as on a Mac,** and the index is schema 2.1:
  received messages, backgrounds, starts and a send's end.
- **Underneath:** the first move to a layered layout: the kernel, the stores' new homes, a layer
  test that only lets the baseline shrink, and what only tests use moved under
  `internal/tooling`. A parity pass that matches its stamp no longer dirties the tree.

## v0.1.0 (25 October 2026)

The first release. skein runs a project's Claude Code agents from one roster, through tmux
or Superset, on macOS and Linux.

- **One roster.** `skein.toml` names each agent, its kind, its team and who it reports to;
  `kinds/<kind>.toml`, `agents/<name>.toml` and `~/.config/skein/machine.toml` hold the
  rest, and `skein config show NAME` says where each value came from. `skein add` writes a
  new agent with its model, effort and context in one command.
- **Plan, then apply.** `plan`, `up` and `up --watch` compare the roster with what runs and
  close the gap; nothing changes without `--apply`, and a dry run at a terminal asks
  before it applies. `start`, `run`, `stop`, `park`, `send`, `release`, `setup` and `job`
  are built.
- **Guards on every start.** The cap, a team's share, a kind's max, the phase, the
  machine's cap, its memory and the account are checked in that order, and a start that
  can't be read refuses. A start that waits for room says which idle agents it would park
  to make it. A resume into a session another live process holds waits until it's free.
- **Stops that lose nothing.** An agent stops only after it stands down clean and pushed;
  a park closes an idle session and keeps its worktree and conversation for its next
  start.
- **Briefed and guarded sessions.** Each session skein starts is told who it is, what it
  is responsible for and what it was last doing, and skein's hooks hold the push gate and
  the ask guard. Notes sent to a sleeping agent wake it.
- **Status from Claude itself.** Busy, idle or waiting is what Claude Code reports; what
  can't be read says unread, never idle. `skein doctor` names stale git locks, contract
  mismatches and settings it can't read, with the fix for each.
- **The view.** `skein view` serves a read-only page on loopback: the fleet as a board and
  a list, each agent's panel, the accounts, the queue and the sessions skein didn't start.
  The list filters by state and groups by team or by state, and an agent that can't start
  says why it waits.
  An answer waits at most 800 ms for a transcript still being read; that agent's context
  and tokens show as unread, with the reason, until the read finishes.
- **Heavy jobs take turns.** `skein job` gives a machine's heavy runs a slot each, waiters
  in order.
