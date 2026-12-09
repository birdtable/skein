# What changed

What changed in each release of skein, newest first, in plain words. A release is a tag on
main made by `make release`, built from that tag. Below 1.0, a feature raises the minor
number (v0.2.0) and a fix the patch number (v0.1.1). `skein version` says which one is
running, and a build no release reaches calls itself `v0.0.0-<commit>`.

Each change writes its own line in plain words as it is made (a change file, `changie new`),
and `make release` gathers them into the version's entry before the tag is made: what a
person running skein would notice, not the commit log.

## v0.4.0 (9 December 2026)

Proven with Claude Code 2.1.340.

v0.4.0 is built to run a fleet unattended for long stretches. **It is a breaking release with no migration from v0.3:** install it fresh.

### Upgrading from v0.3

1. Stop the v0.3 fleet: `skein down`.
2. Install v0.4.0.
3. Run `skein setup --apply` for each fleet. Then run `skein up --apply --watch` once, to install the Engine's login unit and hand over to it. A plain `skein up --apply` runs one round with the Engine started detached and not kept up at login.
4. Run `skein check` on your roster.
   - It names each `[defaults]` deny glob that puts a flag between wildcards, since those refuse a whole chained line. Replace each one with the `[rules]` table that check prints, then run check again.
   - Old config forms are refused with an error that names the new form.
   - Settings removed in v0.4.0 are refused by name.
5. Restart every agent. A session started before the upgrade can't read the roster until it restarts.

The old state folder may then be deleted: `~/.local/state/skein`, including v0.3's `index-*.db`, spool and `.jsonl` files.

**What doesn't carry over:**
- The ledger starts new, and old files are left unread.
- Queued starts are forgotten, so ask again.
- Undelivered notes are lost, so let inboxes empty first.
- `skein report` shows no events from before the upgrade.

**What does:** agents resume their conversations. For a new one, run `skein start <name> --apply --fresh`. An agent that had finished, or was left down, may be started again, so read `skein plan` before `up`.

### Recommended

Keep a daily backup. Add this to `machine.toml`, then run `skein check`:

    [backup]
    to    = "~/Backups/skein"
    every = "24h"
    keep  = 7

Pin Claude Code to the version above. If it updates itself, `skein status` warns that the runtime differs from the one this release was proven with.

### What's new

- **The state folder holds only databases.** Beside them are the Engine's own files, what's handed to a runtime (settings, MCP, the wake file, the stand-down request) and logs. Fleets, launches, holds, session bindings, the project registry and the Engine's last start are all rows now. The database's version is recorded, and a database newer than the program is refused.
- **The Engine is the one writer.** With the Engine down:
  - `skein send`, `start`, `run`, `park` and `down` refuse and say how to start it.
  - `skein up` starts the Engine first.
  - `skein stop` still stands agents down by the usual rule.
- **Long-run guards.** All their times and limits are settings with defaults:
  - a watchdog for the Engine;
  - a restart limit;
  - a usage limit held as a state, with the failed turn retried;
  - a scheduled prune of scratch and logs, including at the disk floor;
  - store retention by `keep_days`.
- **Decisions are recorded.** A question from the top of a chain is recorded and doesn't block while unattended.
- **Token use, visible.** The worker reads each launched agent's transcript into the record, so the budget and context warnings fire with no view open. `skein report` covers every session: tokens by action kind, cache efficiency, store size and growth, and the runtime version.
- **Status tells the truth.** Agents' states come from hook events first. An agent idle at its prompt reads idle, and stop settles on it. A stalled heavy-slot holder is shown in status and the view.
- **Notes past an agent's cap become a digest,** not a refusal.
- **OS code is in platform packages** (go-proc, go-files, go-gitrun, go-sql), with no per-OS files in skein.

### Known limits

- With the Engine down, the hook's unsent folder grows until the Engine starts and takes it in.
- With the Engine down, outside-call and forge-call counts aren't kept.
- Call counts can undercount after a crash, because a long-running command sends its call records in batches.
- Windows isn't supported. Use WSL.

### Every change

- skein-engine is a second program, in the release archives beside skein. It listens on a socket in skein's state folder, `engine/engine.sock`, that only its owner may reach, answers "are you up" with the contract version skein speaks, and on Ctrl+C or SIGTERM stops and removes the socket.
- skein-engine owns fleets: on its socket, `POST /own` with a fleet's name and its roster file owns it, `POST /let-go` lets it go, and `GET /fleets` says which it owns and since when. Each message carries the contract version, and one of another version is refused.
- **One Engine per user runs every fleet's watch.** `up --apply --watch` now lists the fleet with skein's Engine, a single login unit per user (`dev.skein.engine` under launchd, `skein-engine.service` as a systemd user unit), in place of a unit for each project. The Engine runs each listed fleet's watch as a separate worker process, with the PATH, HOME and config home of the shell that ran up, so a crash or panic in one fleet's watch ends no other's. A worker that ends runs again after 10 seconds while its fleet is listed, and the login service brings the Engine itself back after a crash. `down --apply` takes the fleet off the list; the Engine runs on, its unit kept, and `skein engine stop --apply` stops it. A project's own watch unit from before (`dev.skein.<project>`, `skein-watch-<project>.service`) is removed as its fleet is handed over, by `up --apply --watch` or by `setup --apply` in that roster's folder, which also names any other project's old unit and the line that moves it. Starting the Engine at boot with nobody logged in stays the person's step (a login item on macOS, `loginctl enable-linger` on Linux).
- skein-engine opens its databases in skein's state folder: the machine's, `_machine/machine.duckdb`, as it starts and before it listens, and a fleet's, `<fleet>/fleet.duckdb`, as it owns the fleet, each fleet's written through one writer. It closes a fleet's database as it lets the fleet go, and every database at the stop. A database it can't open is said: the machine's stops the start, and a fleet's refuses the fleet. Built without cgo, skein-engine has no database and does not start.
- The release carries skein-engine beside skein: every archive holds it, and the Linux .deb and .rpm put it at `/usr/bin/skein-engine`. It is built with cgo, for DuckDB's library, on each system's own machine. On macOS it needs macOS 15.0 or later. On Linux it is statically linked, so the packages still depend on no other package. THIRD_PARTY_NOTICES now also carries DuckDB's own licence files.
- The Engine runs each fleet's rounds as `skein engine worker --apply --fleet <roster>`, a hidden command of its own, in place of `skein up --apply --watch --foreground`. Each worker is still a process of its own, with the environment of the `up` that handed the fleet over, so a fault or a slow step in one fleet's rounds reaches no other fleet. A stop's signal ends a worker's watch cleanly, its round finished. Without `--apply` the worker is refused and plans nothing.
- `skein up --apply --watch` no longer runs a watch in your terminal. It hands the fleet to skein's Engine, which runs the fleet's rounds in a worker of its own. If you ran `skein up --apply --watch --foreground` before, that is refused now. To keep one fleet's rounds in a terminal, run `skein engine worker --apply --fleet /path/to/skein.toml`; `skein-engine` runs the Engine for every fleet handed to it. `--log`, `--past-limit` and `--account` with `--watch` are refused too, since the Engine's worker takes no flags: give `--past-limit` or `--account` to `skein up --apply` without `--watch`, which makes one round. On a system with no login service (Windows, FreeBSD), `up --apply --watch` hands the fleet over and names the `skein-engine` to run in a terminal, and `skein down --apply` takes it back.
- skein-engine says what it does when run. Given an argument it says it takes none and ends 2, and run bare it says where it listens, and that it stopped when it is signalled.
- A person's `skein up` and `skein start` ask skein-engine whether it is up, on its socket in skein's state folder. Where it does not answer and the Engine's unit is installed but not running, the login service starts it, said in one line; a dry run says it would and starts nothing. Where the unit is not installed, one line says `the Engine is not installed, so it was not started: skein up --apply --watch installs it`; where it or the socket can't be read, one line says what could not be read; either way the command runs its own round as before. An agent's command, the Engine's own workers and the hook never start it.
- `skein stop --all` tells skein-engine, where it answers, to let the fleet go: one request, which a dry run does not send. Where the request fails, one line says so and the command goes on; an engine that is not up, or does not own the fleet, is not told and nothing is said. `skein up --apply` makes one round of its own and hands skein-engine nothing; only `skein up --apply --watch` hands the fleet over.
- skein-engine runs a worker for each fleet it owns: the skein beside it, as `skein engine worker --apply --fleet <roster>`, each a process of its own, so a fault in one fleet's worker ends no other. A fleet let go has its worker ended. The fleets it owns are kept in the engine folder's `fleets.json`, so a new skein-engine owns them again as it starts, and says which listed fleet it could not own.
- Output piped or captured never carries colour: `CLICOLOR_FORCE` no longer forces it. At a terminal, `NO_COLOR` still turns it off.
- `skein check` suggests the nearest name for a misspelt table too: `[teamz.core]` in skein.toml or `[jbos.heavy-test]` in machine.toml now says "Did you mean teams?" or "Did you mean jobs?" with its file and line, as a misspelt key already did. A misspelt security table, such as `[rulez.irreversible]`, is now refused, as a misspelt key in it is: check used to only warn of it and read the file past it, so a roster holding one that ran before stops at check until the table is spelt right.
- `skein --help` and the exit codes page list codes 0 to 5, the ones a command ends on. 6, declined, ends no command.
- One skein-engine runs for a user. It takes its lock, `engine.lock` in skein's state folder, before it opens a database or listens. A second skein-engine of the same user is refused with exit code 3 and a line naming the process that holds the lock and since when.
- A person's `skein up` and `skein start` no longer take a socket they may not reach, or a command cancelled while asking, for an Engine that is down: only a socket that is not there or refuses the call is, and only then is the Engine's unit started. The first two are said as what could not be read.
- The Engine's worker for a fleet sends each agent's state to skein-engine on its socket each round: running, parked or stopped, with its session and launcher, and, at most once a minute, a running agent's sign of life. skein-engine commits each into the fleet's database. A send that fails is said in the worker's log, once until it changes, and sent again next round, and the round goes on.
- The Engine's socket is in a short private folder: `$XDG_RUNTIME_DIR/skein/engine` where the system gives one, and otherwise `skein-<uid>/engine` in the Engine's own temp folder, made readable by you alone. Before, it was under skein's state folder, and a deep state folder could make the socket's path too long to listen on (104 bytes on macOS). The Engine writes the socket's path to `engine/socket` in skein's state folder, and every skein command reads it there, so a command run with another temp folder, as each agent has, still finds the Engine. The Engine's service no longer takes the `TMPDIR` of the shell that installed it. A connection to the socket from any other account is closed before the Engine reads a byte of it.
- The Engine's login unit, under launchd or systemd, runs `skein-engine` from the folder `skein` is in, and never looks for it on `PATH`. `skein setup` writes and loads an installed unit again where it still runs `skein engine run`. Where `skein-engine` is not beside `skein`, as after `go install`, `skein setup` says so and leaves the unit alone, and `skein up --apply --watch` refuses (exit 4) before it changes anything. Where no login service runs, up names the `skein-engine` to run in a terminal.
- A running skein-engine follows its list of fleets every 2 seconds: a fleet `skein up --apply --watch` puts on it is owned and its worker starts, and one taken off is let go and its worker ended, with no restart. A list it can't read changes nothing and is said once.
- machine.toml takes a floor per fleet, [fleets.<project>] floor, a count of the cap's places that fleet keeps. A start that would take a place inside another fleet's unused floor is held, as at the machine cap. skein check refuses a floor under 0 or floors adding up to more than the cap, which is derived from the machine where floors are written and no cap is.
- `skein.toml` takes `[record]`: `classes`, how much of each kind of content is kept, and `retention`, for how long and what is kept after. `check` refuses one it cannot apply as written. Nothing acts on `classes` or `retention` yet: no content is cut down or deleted by them.
- `skein engine run` is gone: the Engine is now skein-engine, which the Engine's login unit runs from skein's own folder. `skein up` no longer takes `--foreground` or `--log`: `skein up --apply --watch` hands the fleet to the Engine, whose worker writes the fleet's lines to watch.log in its state folder. After installing both programs, `skein` and `skein-engine`, run `skein setup --apply` in each fleet's folder, then `skein up --apply --watch`. Each setup moves that fleet's own watch unit from an older skein to the Engine, and moves a login unit that still runs `skein engine run` to skein-engine. Until a fleet's setup runs, its old unit still runs `skein up --apply --watch --foreground`, which ends at once on a flag skein no longer takes and is started again and again, and no rounds of that fleet run. Until the login unit is moved, it ends at every start and no fleet's rounds run; `skein doctor` says so, naming `skein setup --apply`. There is no upgrade command: these two lines are the upgrade.
- skein verify checks the fleet's ledger as skein-engine keeps it in the fleet's database: each machine's chain on its own, one line a machine, the chain whole with its head or the line where it breaks. It asks the Engine through its socket and only reads. It exits 0 when every chain holds, 1 when one breaks, and 4 when the Engine could not be read.
- `skein status --json` carries, for each agent of a fleet handed to the Engine, the row skein-engine holds of it: running, parked or stopped, on which machine, since when, and when it was last seen alive, as `engine` with source `engine`. It sits beside the agent's state, which it never replaces. Where skein-engine does not answer within 2 seconds, status says so once under "not read" and reads every state as before; it never starts skein-engine, and a fleet never handed to the Engine reads nothing from it.
- skein-engine records in each fleet's database which machine runs the fleet's rounds, and since when. The fleet's worker sends this on its first round, and again on a later round if the send failed.
- `[engine]` in machine.toml sets how the Engine comes back after it dies: `restart_pause` is the pause before each start again (60s unless set, at least 5s), and `restart = "off"` leaves it stopped. `skein setup --apply` writes both into an installed login unit.
- With `to` and `every` under `[backup]` in machine.toml, skein-engine copies each of its databases into that folder as often as you say, keeping the newest `keep` of each.
- skein.toml takes a `[notify]` table: `digest` (how long info notices are held so they go out as one), `quiet` (a span of the day, such as `22:00-07:00`, when only the `urgent` kinds go out at once; ask and approval by default), `[[notify.route]]` (the notice kinds a route carries, `to` the operator, the agent's lead or a named agent, through `inbox` or the operator's `push` channel, with `escalate` after which the next route for the kind is the next step), and `[notify.channel.<name>] content`. `skein check` reads and checks each, by line, with the nearest word for a misspelt one. Notices are not yet sent by route.
- skein-engine keeps the count of the messages agents send and the CI runs they asked to be told of: the count in the machine's database, each wait in its fleet's, where skein kept two files per agent and per fleet. With no skein-engine answering, a message is sent uncounted and the guard records that it could not count, and with the fleet not handed to the Engine `skein wait --apply` ends not ready, naming the line to type, and the fleet watch reports the waits as unread. The two old files are not read.
- When a session's hook and the skein that started the session speak different contract versions, both now say it in the same words: `contract mismatch`, the two versions, and that the fix is to update the plugin and skein on that host to one release.
- After an upgrade, the Engine and its fleets' workers move to the new build by themselves. skein-engine reads its own program and the skein beside it as it runs. Once either is a new file, it says so in engine.log and ends with code 4, so its login unit starts the new one, which runs every fleet's worker from the new skein. `skein up --apply --watch` restarts the Engine only when it does not run. The Engine's workers no longer take a watch lock: the Engine runs one worker for each fleet. So `skein doctor` and `skein status` no longer name a watch that runs another skein, and `skein status --json` has no `watch` field. Where launchd refuses to remove a fleet's unit from an older skein, `skein down` now refuses, naming it, and no longer stops a watch by the pid in its lock. While another command holds a fleet's round, `skein send` and `skein release` say the watch delivers the note in its next round, without its pid.
- The slot hook no longer takes a heredoc's text for a command on a line it cannot read as a shell line (zsh's `${=r}`, for one). A line it still holds is told as that: which part could not be read, and which text matched.
- `skein doctor` says how old the newest backup of each database is and where it is, or that no backup is set.
- skein-engine fires the timers it keeps for agents on this machine every 2 seconds, including those that came due while it was down, which it says fired late and by how much. A note an agent's hook has not taken nudges the hook again until the session takes it. A kind of timer nothing on the machine fires yet is said once and kept.
- **`start --apply` and `run --apply` hand their plan to the Engine's worker for the fleet.** Where the Engine runs a worker for the fleet, `start` still plans in your shell and shows you the plan; the worker then applies it under the fleet's round lock, as you (an agent's `--past-limit` is refused there as it is on its own command), and only if the fleet still plans the same, else nothing is applied and the start says to run it again. Where an Engine runs and takes nothing of it, with no worker for the fleet, or because your command reads another config folder or Claude home than the worker's, the command refuses, says why, does nothing and ends not ready (exit 4); with no Engine running it applies its own round as before. A start the Engine took waits up to five minutes for each action it plans (fourteen at most), says in one line that the worker is applying it once that passes a minute, and past that ends not ready (exit 4) and never applies a second time from your shell; `skein status` shows what runs. `run`'s wait hands each try, and a try the worker refuses keeps the wait going. `park --apply` hands its close to the worker the same way, which reads the agent idle at its prompt again as it closes it. `stop NAME --apply` hands the worker its ask to stand down, waits in your shell with the same bound and words as before, and hands it the close, which the worker reads again for unsaved work and refuses where the agent now runs another session than the one asked; your shell never closes a session the Engine took. `stop --all` and `stop --team` do the same for each agent: one ask for them all, then each close, leaves before their leads, with the same summary and exit codes as before.
- `skein down` takes the project off the Engine and no longer stops the Engine or removes its login unit when no fleet is left.
- **`up --apply` and `release --apply` hand their plan to the Engine's worker for the fleet.** As `start` does: your shell plans and shows, the worker applies under the fleet's round lock, as you, and only if the fleet still plans the same. `up` lifts the stop holds itself before it hands on, so an agent stopped after that stays stopped; `up --watch` is unchanged. `release` hands over both a start and the nudge of a running session, and says what came of the nudge. Where an Engine runs and takes nothing of one, it refuses with why and does nothing (exit 4). A round the Engine took is waited for five minutes for each planned action.
- `[record] anchor` in `skein.toml` sends the head of a fleet's ledger chain, as skein-engine keeps it, to a time stamp service or a folder, and `skein verify` lists each anchor and gap. Today that chain gets a line when the machine that orchestrates the fleet is first recorded or changes, and when it is restored, not for the actions in the local ledger file.
- A tool call in a session skein started is refused when skein-engine does not answer, saying skein is not up. A person starts it with `skein engine start`. A prompt and a stop are never refused for it.
- skein engine start starts a stopped Engine through the service manager, waits for it to answer and lists the fleets it resumes with their agents. It is a dry run without --apply, and an agent is refused.
- **`send --apply`, `remove` and `team` act on sessions through the Engine's worker for the fleet.** `send` still posts the note itself and hands the wake on, as `release` does. `remove` writes its hold and edits the roster itself and hands the stand-down on; `team` hands on each restart's stand-down and start. A refusal in the worker is the command's refusal, so an agent with unsaved work stays in the roster. Where an Engine runs and takes nothing of one, the part handed on is refused with why and not done (exit 4).
- skein engine stop stops the Engine after showing the fleets and agents on the machine, and it stays stopped; skein engine restart stops and starts it. Both are a dry run without --apply, and an agent is refused.
- skein backup, skein export and skein verify, run by a person while the Engine is stopped, start it through the service manager as skein up and skein start do, say so in one line, and go on. A dry run says it would and starts nothing, an agent's command starts nothing, and the hook never starts it. Where it can't be started, the line says why, and verify names skein engine start --apply.
- While the installed Engine is down, skein status ends with when it was last up, how it stopped (stopped by you, out of memory or crashed), the last lines of its log and the line that starts it.
- `skein setup` says, where launchd or systemd runs skein-engine, that it starts at your login and not at boot with nobody logged in, and the step that changes that (on Linux, `loginctl enable-linger`). skein never takes that step itself.
- Agents running from before the upgrade aren't stood down for being idle until they get a ticket or start fresh.
- When a person's command starts skein-engine because it does not answer, its line names `skein engine start`, the command that does the same by hand.
- skein-engine applies a command for a fleet it was never handed: it runs a worker for that fleet that applies the command and anything else sent while it runs, then ends once nothing waits. That worker makes no rounds of its own, so only `skein up --apply --watch` keeps a fleet's rounds running.
- skein status says that every agent's tool call is refused while the installed Engine is down, and skein engine stop and restart say it in their plan.
- skein-engine serves the live view on machine.toml's `view_addr` while it runs, through the `skein` beside it, and stops serving it when it stops. A view that ends is started again after a pause.
- skein engine log prints the last lines of the Engine's log, whether the Engine is up or down, and starts nothing.
- The slot hook reads a heredoc or here-string fed to a shell as the script it runs, and holds a shell whose script it cannot see, as one reading a pipe, since it may run anything.
- The ledger is kept by skein-engine, in each fleet's database. skein starts a new one: a `runs.jsonl` from before stays where it is, unread. Agents still resume their conversations. A start that was queued loses its mark, its place in the wait, its `--fresh` and its `--account`; skein no longer knows that you stopped an agent or that it finished, so `up` may start it again, resuming it; and `status` may call an agent that ran before "not started".
- With skein-engine down, `up`, `start` and `run` start nothing and say why, and a command that still runs says its line was not recorded.
- `skein engine stop --park-first` parks each agent idle at its prompt before the Engine stops, keeping its worktree and its conversation for its next start. If any agent is mid turn or waiting on a person, it is named, and nothing is parked or stopped.
- skein also keeps its record of calls to outside programs in the database skein-engine holds for the machine. They are sent several at a time, about every 10 seconds and when a command ends, so a crash can lose from that database the ones not yet sent.
- skein keeps its record of each command that changes something in the database skein-engine holds for the machine, not in a file of its own, which you can delete (cli-runs.jsonl in skein's state folder). With no skein-engine running the command does what it always did and says the run was not recorded.
- As skein-engine starts again, each fleet it runs gets a ledger line saying from when to when the Engine was down.
- The Engine's login unit keeps the folder of the git that the shell writing it finds on its PATH.
- skein's fetch of a clone does not recurse into its submodules.
- The watch tells each stall and wait once, as skein-engine's notices for the fleet remember, and no longer keeps notified.json or notify-retry.json. A lead, and a CI run's pusher, is told as before. The operator is told only where skein.toml's [notify] routes the finding: with no route, nothing is pushed. While the Engine can't be reached, a round tells nothing, says so once, and the next round that reaches it tells what was missed.
- `skein plan` and `skein doctor` warn when machine.toml sets `[notify] ntfy` and skein.toml has no `[[notify.route]]`, since nothing is sent to that channel until a route names it.
- `skein view` serves nothing itself: it says where the Engine serves the live view, opened on your project, and where nothing answers it says so and names `skein engine start`. `skein setup --apply` on macOS removes the launchd agent that served the view before, so the Engine can take its address. Until then the Engine waits behind it.
- After upgrading, run `skein setup --apply` once: on macOS it removes the old view's launchd agent, so the Engine serves the live view.
- `skein prune` removes `notified.json` and `notify-retry.json` from a project's state folder: an older skein kept notices in them, and notices are now rows in the fleet's database.
- `skein status`, the plan and the commands over a fleet read an agent's last hook event from skein-engine, whether or not it owns the fleet. With no skein-engine running they go by Claude's list and session records, and `status` and the plan say that the hook events are unread and why.
- `skein doctor --edges` counts the calls to outside programs that skein-engine's database for the machine holds as well as the record on disk, each call once, however many there are. Where that database is there and skein-engine does not answer, doctor says so as something it could not read.
- **A command the Engine takes nothing of is refused.** Where an Engine runs and has no worker for the fleet, or its worker declines the command, `up`, `start`, `run`, `park`, `stop`, `release`, `send`, `remove` and `team` no longer do that part from your shell: they say why and end not ready (exit 4). With no Engine running they act as before.
- The view reads the hook events from skein-engine only. Without skein-engine, a running session's state comes from the session list and records, and a past moment shows unknown.
- `up`, `start`, `run`, `park` and `send` start skein-engine when it does not answer, through its login unit where one is installed, else the `skein-engine` beside `skein`, and say so; an Engine started that way is not kept up at login, which the line and `skein doctor` say, with `skein up --apply --watch` to keep it. One that can't be started within 30 seconds, or a `skein` with no `skein-engine` beside it, refuses, not ready, saying what failed and how to start it, where before the command ran its own round. `skein stop` never starts the Engine: with it down, stop asks for the stand-down itself, as before, and says its lines are not recorded; its dry run names an agent mid turn.
- `skein engine start` and `skein engine restart` work with no unit installed, and `skein up --apply --watch` stops an Engine running with no unit before it installs one, so one Engine runs.
- **The Engine releases a stop's hold.** `start` and `up` no longer release the hold themselves: the Engine's worker does. `remove`'s hold is written by the worker too, so a `remove` the Engine takes nothing of holds nothing.
- skein writes no day files of events. An event is a row in skein-engine's database, kept in a small file until it is written, so with no skein-engine running the files wait for it. The records of skein's own outside calls are not kept while it is down.
- An agent can run none of the `skein engine` commands: `engine worker` and `engine web` refuse it too, and the Engine names no agent to the worker and page it starts.
- What skein reads of what happened (status's refusals, the morning report, doctor, whether you are focused on an agent) now comes from the database skein-engine holds, never the spool's files. With skein-engine not running it says so.
- Notes sent to an agent wait in skein-engine, in the fleet's database, instead of an inbox file in the agent's folder; the agent's hook watches a small wake file there instead. A note delivered or dropped stays in the database, with when it left the inbox and, for a dropped one, why. A renamed agent keeps the notes held for it. Notes left in an inbox file from an earlier version are not read: let them be delivered before you upgrade, or send them again.
- With skein-engine down, `skein send` holds nothing and says why, and an agent's hook delivers nothing until it is up.
- **Two stops at once keep both holds.** Stops, parks and releases made at the same moment each keep what they hold down: the file of holds has a short lock of its own, so no stop writes over another's, and neither a stop's hold nor `up` and `start` lifting one waits for the fleet's round.
- `skein view` keeps what it has read of each transcript in the fleet's record that skein-engine holds, not in a file of its own, and the next `skein view` goes on from there. A transcript of a fleet skein-engine doesn't hold, or with skein-engine down, is read from its start, as before.
- **No round lock.** A fleet's rounds and the commands handed to its Engine take turns inside the Engine's worker, one at a time, so two at once never start or close the same agent twice. A command in your shell no longer waits for a round: `send` posts its note and the agent's hook takes it, with no "queued" ending while a round runs, and `up`, `start`, `run` and `release` plan at once and leave the apply to the worker. A `park` still never closes an agent mid turn; it waits at most 5 seconds for a round under way, then says so and ends busy (exit 3). There is no `round.lock` file any more.
- The Engine keeps each of its runs in the machine database: whether its login unit or a person started it, when it was last up, and when and why it stopped. A unit installed before this reads as started by hand until it is written again.
- A start handed to the Engine runs without a Claude home its caller has unset, and an apply through the Engine ends on the command's own closing words, under the line saying the Engine's worker applied it.
- skein no longer keeps an index of what it has read. `skein doctor` no longer reports one, and its `--rebuild-index` and `--apply` flags are gone, since doctor changes nothing. The `index-*.db` files an earlier version left in skein's state folder are no longer read, and can be deleted.
- `skein view` no longer fills skein's own index with the ledger and the run logs, and no longer warns when the index won't open. Nothing the view shows comes from the index any more, and `skein doctor` may show the index falling behind.
- `[[verdicts]]` is no longer a key in skein.toml: nothing read it. A roster that still sets it, an empty `verdicts = []` included, is refused at its line until you delete it.
- **A stop just after the Engine lets a fleet go is answered.** A stop or start handed to the Engine a moment after it let the fleet go no longer waits five minutes for a worker that was ending: it goes to the worker the Engine starts for it.
- A hook event whose data is too large for a row now keeps that data whole in the fleet's database, written with its row, where before it was cut to fit. An event is kept on disk for skein-engine only when its send fails or is skipped, not before every send.
- `status`'s count of the forge calls each agent made, `doctor --edges`'s outside calls and whether you are focused on an agent read only skein-engine's database; where the build has no read of it, they say so instead of reading the spool's files. The view no longer looks for a project's spool folder: its history says how far back the transcripts reach, and says when it reads no hook events.
- When skein and skein-engine speak different door numbers, either side refuses the message in one sentence of its own: `door mismatch`, the two numbers, and the line to type, `skein engine restart`. A tool call refused for it says that sentence, and the hook starts and restarts nothing.
- On Windows, an agent's memory is now its private working set, the figure macOS's physical footprint and Linux's PSS sit beside, where it was its private commit. Every system's figure is read through go-proc.
- `skein job stop` ends a run only by the process tree `skein job` made for it. A slot an older skein wrote, which names a process group and no tree, is refused by name and frees when its run exits.
- The Engine's login unit, the launchd plist on macOS and the systemd user unit on Linux, is now written by go-proc's service package. The first `skein up --apply --watch` after the upgrade writes the unit once more, in the new form, and an Engine log an older unit left readable by others is made the owner's alone.
- `skein stop --wait` and `skein run --wait` end by the end of the wait and 30 seconds more, even when the Engine took the stop or the start and has not said it is done. Before, they could wait up to five minutes on the Engine whatever `--wait` said. They end not ready (exit 4), and `skein stop` gives the line that asks again.
- A start that waits for skein-engine before its checks run is shown as "queued" with no place, where a dry run of `up` said "queued 0th".
- **status says when Claude Code is a version skein was not proven on.** Where the machine runs a Claude Code version outside the ones skein has read, `skein status` says so in one line, naming the version the release was proven on, as `skein doctor` already did. The release notes name that version.
- On Windows, skein reads memory, swap, boot time and cores the same way it does on Linux and macOS. Swap in use is now the pages in use of every page file, and the line saying Windows keeps no memory pressure has new words.
- A start in a folder that is in no git repository, as every instance's own folder is, has that folder trusted in its Claude config home first, so the session no longer waits at Claude's trust dialog. The plan, `doctor` and `status` name such a folder as untrusted until it is.
- `trust_folders` in skein.toml, true when left out, says whether a start marks its folders trusted in Claude first. With `trust_folders = false` skein writes no trust, the plan says the dialog is yours, and a start goes ahead as it did before skein wrote any.
- skein finds git where a login unit's short PATH does not reach, such as Homebrew's `/opt/homebrew/bin/git`, so the Engine's worker reads and writes git as a shell does. A git that another account can change is passed over, and with none found the error names every place skein looked.
- A repo's main clone is armed again by any round, not only ahead of a start, when hatch reads it as not armed: a bump of the pinned hatch on origin's default branch no longer leaves every push red until a person arms the clone by hand. `rearm = false` in `[repos."owner/name"]` keeps the old way, arming only ahead of a start; `check` refuses `rearm = true` for a repo whose hooks are `"none"` or a hook manager.
- `skein send` no longer leaves a note for someone to release by hand. It waits for the fleet's turn up to `[send] wait` in skein.toml (30s unless set, at most 45s), and past that the fleet's next round delivers the note. An agent whose hook does not take a note while it sits idle at its prompt is parked, and the next round resumes it with the note.
- A start whose session another account wrote in the same Claude home, after cswap switched the home's login, now starts fresh with its brief instead of resuming into Claude's "This session belongs to another account" dialog. The plan names both accounts. `account_dialog = "report"` resumes into the dialog instead. `skein check` refuses any other value.
- When an agent sits at a dialog, the note to its lead now names the agent's kind, or says the kind is unread.
- An on-demand agent that crashed or exited with its work unfinished starts again by itself: an open ticket, or a commit or a change no remote holds, starts it through the plan under every start check. One a person or a lead stopped, parked or asked to stand down stays down. The Engine's worker also runs a round at least once a minute when nothing changes. Both are skein.toml's new `[sweep]` table (`every`, `restart`, `restart_after`), and docs/configuration.md says each key's default.
- An agent that went on with its work after a dialog skein's hooks do not name, such as an account's, reads as working in `status` and the view, not as waiting on you because Claude's session list still says "dialog open".
- The push gate judges the roster only when the push changes a roster file (`skein.toml`, or a file under `kinds/` or `agents/`). A run log pushed from a clone whose base holds a roster that no longer loads now goes through; a push that changes the roster to one that does not load is still refused.
- `skein job` passes a quit (Ctrl+\) and a hangup to the command it holds, as well as an interrupt and a terminate, so closing the terminal no longer leaves the command running unheld. On Windows it starts the command instead of refusing it. tmux's first-start check runs its test pane through tmux's own shell, so it no longer names the system it is on.
- In a state nobody watches (`unattended = true`), a notice still goes to the agent's lead, and a step to the operator is held instead of pushed: it waits, with the reason `unattended`, and goes if it is still open once the state is attended again. `[states.<name>] tell` names the kinds (`info`, `ask`, `approval`) that still reach the operator then. `skein check` refuses an unknown kind, and a `tell` on a state that is not unattended.
- `hold_awake = "while-working"` holds the machine through the same code on every system. On Linux the hold now asks logind to hold off both idle and sleep (`systemd-inhibit --what=sleep:idle`), and the hook no longer writes a log file to start it. A `/clear` or a compaction says `kept` and adds no second hold.
- The root check (R6) reads one cross-system answer: root on Linux and macOS, and on Windows an elevated token. What it refuses has not changed.
- Removed keys nothing acted on: `wake_window`, the top-level `standdown`, a phase's `rollout`, `[record]` `classes` and `retention`, and a kind's `ttl`. A file that still sets one is refused, naming the key and the version that removed it. Delete it.
- A kind is no longer required to set a `ttl`.
- An agent that goes down by itself after each start is no longer started again every round. The first restart is at once, and each one after it waits longer than the one before (1m, 2m, 4m), and after 5 such starts in 2 hours the agent is held and its lead is told once. `skein start` naming it starts it. `[sweep]` in skein.toml sets the count, the window and the first pause (`restart_max`, `restart_window`, `restart_gap`).
- A fleet's worker that keeps ending is bound the same way: the Engine's pause doubles from 10s, and after 5 ends in 30 minutes the worker is held, said once in the Engine's log, until the fleet is handed over again or the Engine starts again. `[engine]` in machine.toml sets it (`worker_restart_max`, `worker_restart_window`, `worker_restart_gap`).
- `skein job history` lists each run of `skein job` on this machine: when it was queued, when it took its slot and which one, when it ended and its exit status, who ran it, the command (masked), and the machine's load and memory pressure at its start and end. `--since 24h` and `--agent <name>` narrow it, and `--json` adds each run's `waited_s` and `ran_s`. skein-engine keeps the runs in the machine's database for `[engine] job_history_days` in machine.toml (90 unless set), and `skein check` refuses a value below 1. With skein-engine down, a job still runs and says once that it was not kept.
- skein no longer moves or removes what an older skein left: `setup` and `up --watch` leave a watch unit from before the Engine and the old view agent alone, `down` takes the fleet off the Engine and nothing else, and `prune` leaves the old notice files. A v0.4.0 install starts fresh.
- skein and skein-engine speak to each other under a number of their own, the door's, which starts at 1 and is raised only when a message between them changes. A skein and an engine of different numbers refuse each other and say both numbers. The number a session is started under, which its hooks are held to, is a separate one and stays 2, so an engine of a new door number refuses no hook of a session started before it.
- `skein status` shows how fast each agent's context is rising, and the time left to its limit at that rate: "context 240,873 of 300,000, rising 2,900 a minute, about 20m left". It reads the agent's replies over `context_window` (30m unless set) and says nothing where fewer than two replies fall in it.
- When an agent's context passes `context_warn` percent of its limit (80 unless set), the agent and its lead each get one note asking it to write its queue state to the run log before compaction. Each climb is told once; after a compaction, the next climb is told again. Both settings go in a roster, kind or agent file, and `skein check` refuses a share outside 50 to 95 or a window outside 5m to 2h.
- When skein.toml's cap is below machine.toml's, `plan` and `doctor` say so, with the seats each team's share gives at each cap: a raised machine cap gives a team no seat while the project's own cap holds. `status` says which cap holds a queued agent, "skein.toml's cap" or the machine cap.
- The Engine's log starts a new file at local midnight and keeps a week of them. `log_keep` under `[engine]` in machine.toml sets how many, and `skein check` refuses fewer than one. `skein engine log` reads back across the days, and names `engine-panic.log` when it holds anything: what the Engine printed before its log took over, or a crash's trace. An installed unit takes the day log once `skein setup --apply` writes it again.
- `[budgets]` in skein.toml is read and checked: `per_run` and `per_item` tokens, and `warn_at`, the percent of a budget at which skein warns (80 when unset). A kind's file may set its own `budget = { per_run = ..., per_item = ... }`. A budget warns and never stops an agent, so `skein check` refuses a `mode` on one, naming its line. `[budgets] skein_overhead` is removed, since nothing acted on it, and `skein check` refuses it: delete it.
- A note that points at a ticket already closed when it was sent, such as a merged pull request, is no longer dropped as soon as it is posted. Before, send or release then said "nothing is held" and the agent never got the note. A held note is now dropped for its ticket only when the ticket closed or moved after the note was sent, and only once the note is older than the five minutes a ticket's state is kept.
- skein.toml refuses a setting in an [[agent]] block and a [[kind]] block, naming the file it goes in: agents/<name>.toml or kinds/<kind>.toml. `skein check --suggest`, which split the old single-file form, is gone.
- `skein hook floor <agent>` shows what a start puts in the agent's context before any work, part by part, in estimated tokens: skein's brief and skills, the plugins and the config home's skills, and Claude's own tool definitions and system prompt, which it says are unread rather than 0. `[brief] chars_per_token` in skein.toml sets the estimate (4 unset). It names the keys that would cut what is on.
- `skills_enabled` in `[runtime.claude]` is an allow-list of the config home's skills a session lists: each other one is turned off for the session through Claude's `skillOverrides`. Unset leaves the home's own.
- A heavy-slot holder whose run has used no CPU time for its job's `stall_after` (default `30m`, `[jobs.<name>]` in machine.toml, which `skein check` refuses when it is not a time) is shown as stalled. `skein job` says so on its line, with how long and since when, above the waiters behind it, and its lead is told once for each stall. skein job samples its command's process tree once a minute. Nothing is ended: the holder or its lead decides, with `skein job stop`. A holder whose tree can't be read is never stalled.
- `skein status` and `skein doctor` say when notices to you are not getting through: how many, since the first failure, the last try and its error, and when skein tries again, until one is delivered. Where skein-engine does not answer, they say whether notices reach you is unread.
- `[notify] operator = "none"` in skein.toml is a project that tells no person: `plan` and `doctor` stop warning of a missing channel or route, `check` refuses a route to the operator, and `config show` and the brief say so.
- An agent idle at its prompt for `[notify] quiet_after` in machine.toml (default `30m`) while it holds live work is told to its lead: work no remote has in its folder, or an open pull request of the branch it has out. It is told once for each idle spell, and the notice closes when the agent moves. `skein check` refuses a `quiet_after` that is not a time. A folder git can't read is no live work, and a repo whose pull requests can't be read is said.
- `skein status` says each agent's model, effort and account on its line, and for a queued agent the limit that holds it. Its JSON carries the model and effort too.
- An agent whose turn the account's usage limit ended reads idle with the note `limit, until 14:40Z`, its account's reset, and is neither told of as stalled nor stood down idle before then. A turn that ended on another API error is continued by a note from skein after `turn_retry_gap` (2m), up to `turn_retries` (3) failed turns in a row; then the agent's lead is told once. Both are machine.toml `[notify]` settings that `skein check` reads.
- `skein doctor` lists each account's limit windows under the switcher's line, named as the plan names them when it holds a start: the five-hour window where the plan has one, the weekly one, and each model's own week, with a window that was not read said as not read.
- A kind declared in kinds/ now counts everywhere one declared in skein.toml did: its max limits its instances in the Engine, prune keeps its instances' folders, and a state's ask may name it. The roster the view reads shows each agent's model, effort and context from agents/<name>.toml.
- The view says in Needs you when notices to you are not getting through: how many, since the first failure, and the last try and what it said, until one is delivered. A notice whose ask has closed still counts until then, in the view, `skein status` and `skein doctor`.
- A message to a teammate past `message_max` in the window is no longer refused: it waits in the teammate's inbox with the others, and skein delivers them together at the next delivery. Only past `message_ceiling` (30 when unset) is a message refused, as a sender in a loop. `message_window` (10m when unset) sets the window; `skein check` reads both.
- `skein send <asker> "<answer>" --decides <ask> --apply` answers a question an unattended state routed to a lead instead of a person, and keeps the answer as that question's decision: who answered, when it was asked and decided, the answer's digest, and `--opinion <agent>` when another agent's view decided it, with a line in the ledger. The question's note to the lead says the line to run. `skein report` now opens with what was decided, then the questions still waiting with no answer. A notice held back in an unattended state is now in the state `cut`.
- The Engine prunes the agents' folders on its own, as `skein prune --apply` does: once a day, and once an hour while the disk is below `[disk] available`, where a start or a heavy run waits. Every project registered on the machine is pruned, including a fleet that is stopped. The same rules apply: scratch untouched for `scratch_days` goes, nothing holding unsaved work or belonging to a live agent goes, and each deletion is said with its reason. `[disk] prune_every` (default `24h`) and `[disk] prune_floor_every` (default `1h`) set the two times, and `skein check` refuses anything that is not a time.
- `skein usage` is built: each agent's tokens (input, output and cache writes) over the last day and week, its account and its ceiling (`per_run`, or none), and whether the day is past `warn_at` of it, then the week's tokens by kind of action and the cache's share of input by model. `--json` prints the same. `[budgets]` takes `day_window` and `week_window` (`"24h"` and `"7d"` when unset), which `skein check` holds to a length above 0. Without skein-engine the tokens say unread, never 0.
- skein-engine measures each of its databases every hour, the machine's and each owned fleet's, and keeps a row a day of each size in the machine's database. `skein doctor` says each database's size and its growth a day over the last week, and warns of one growing faster than `store_growth` under `[disk]` in machine.toml, 1G a day when unset. The morning report says the databases' growth in one line. A size that could not be read is said unread, never 0. skein and skein-engine of this version speak a new door: an Engine still running the release before is refused, and the refusal names the restart line.
- `skein status` and a start's resume rule have skein-engine read each agent's context, and its rise, from its transcripts, instead of reading them in the command. With skein-engine not answering, status says the contexts are unread and shows none, never 0, and `--json` has `"context": null`. An agent whose session's own transcript is not in its folders has no context read, though another transcript is there. skein-engine and skein of this version speak door number 3, and each refuses the other's older number.
- `skein status` and the morning report warn of each agent whose tokens over the day are at `warn_at` of its `per_run` or past it, and of each open work item at `warn_at` of its `per_item` or past it. The watch tells the agent's lead once per item and budget, through its inbox and never the operator's channel, and writes a `budget.warned` ledger line. A budget never stops an agent.
- `skein report` counts every session an agent had in the window, not only the one it is bound to now, so an agent that restarted overnight keeps every session's tokens and the E2E verdicts it sent from each. It reads them from skein-engine's records: the tokens of every call, and the messages each session sent. With skein-engine down, the report says the tokens were not read, never 0. A new section, "Sessions and wakes per agent", gives each agent's session count, the notes delivered to it, and the times held notes woke it, with the notes per wake and the wakes the roster saved against one wake per note. A note delivered within a minute of a session's start counts as the wake that started it; `[report] wake_within` in skein.toml sets how near, up to 10m, and `skein check` refuses a value that is not a time. A session whose transcript could not be read for its messages is named under "Not read". skein-engine and skein must be the same version after this upgrade (the door's number is now 2), so restart skein-engine after installing.
- `skein check` warns on a plain deny that puts a flag between wildcards, such as `Bash(git push * --no-verify*)`. Claude reads such a deny over the whole command line, so it also refused a commit that skipped no hook when a later command in the same line took the same flag. The warning prints the `[rules]` table to use instead, which skein matches against each command on its own.
- A notice that fails names the ntfy channel and never its topic address, which works as a password: in `skein status`, `skein doctor` and the view. The view's item for it is titled Your notices, opens nothing, and says so when whether notices reach you can't be read.
- skein-engine sweeps each fleet's database once a day: the detail of what a session did (its events, tool calls, API calls, steps and cost lines) older than `keep_days` (400 when unset) goes once Claude has written the session's total, the facts of a run and the ledger stay, and each table's sweep is a `swept` line in the ledger with its cut-off and count. `keep_days` is set under `[record]` in `skein.toml`, or for every fleet under `[store]` in machine.toml beside `sweep_every`; `[inbox] note_keep_days` (7 when unset) removes a long note's file that many days after its delivery. `skein check` refuses a value under a day.
- The morning report has a new section, the night in numbers. For each agent and for the fleet it counts restarts, turns that failed at the usage limit, other failed turns and the minutes its sessions ran in the span, from the events skein-engine keeps. A count it could not read says unread, never 0. A new `[report]` table in skein.toml sets how many restarts (`restarts_flag`) and failed turns (`failed_turns_flag`) flag an agent under the table, 3 each by default, and `skein check` refuses a value below 0.
- Where skein's words still named the watch for what the Engine now does, they name the Engine. Doctor says the Engine's user unit cannot be installed with systemd off, and when the Engine's unit is failed it points at the Engine's log and the fleet's crash log, each at its own path. `up --watch` says which config home the fleet's worker runs with. The worker's log files keep their names, `watch.log` and `watch.crash.log`.
- `skein usage` and the view show where an agent's tokens go by the kind of tool that spent them: Claude Code's own tools are read, search, write, run, web, spawn or message once the engine opens the fleet's database, where before every tool read as unclassed. A tool skein does not know, an MCP server's among them, is still listed unclassed by its name.
- `skein status` names each heavy-job slot held by one of the project's agents whose run has used no CPU time for its job's `stall_after`: the slot, who holds it and with what, how long its run has been quiet and since when, and how many wait behind it. Nothing is ended. A slot whose holder could not be read is said unread, never stalled.
- `account_dialog = "resume"` resumes an agent whose session another account wrote, in the same config home, past Claude's "This session belongs to another account" dialog, using Claude's own switch, so it keeps its conversation and no dialog stands before its brief. `fresh` is still the default. With `report`, the agent's lead is now told through its inbox as the session opens, naming the agent, its kind and both accounts.
- The view's Needs you lists a heavy-job slot whose run has used no CPU time for its job's `stall_after`: who holds it, how long it has been quiet, who waits behind it, and that nothing was ended. A run started outside any project shows on the home, as this machine's. A slot whose holder could not be read is a quiet unread line under the machine strip, never an item.
- An agent whose turn the account's usage limit ended is continued once the reset has passed: skein posts it one note telling it to carry on, `limit_resume_after` (5m, a machine.toml `[notify]` setting `skein check` reads) after the reset, never to a person and never twice. A limited agent whose account shows no full window now reads `limit, reset unread`, not plain idle, and gets no continue.
- doctor counts the notices to you that failed in the last day because machine.toml's [notify] names no push channel, status warns that no notice reaches you while the Engine runs a fleet with no channel, and the morning report lists each recipient's notices delivered and failed, with failures to you under what needs you.
- `[brief] max_chars` in `skein.toml` caps the brief a start gives each agent: 9500 characters when unset, as before, and from 2000 to 9500 when set. Past the cap the instructions are cut, each cut naming the file to read for the rest.
- `skein hook floor` reads each part of the start context twice, before the roster's cuts and after them, so the effect of `plugins_enabled`, `skills_enabled` and `max_chars` can be read side by side. Its `--json` holds the two readings as `before` and `after`.
- The morning report's night in numbers also shows each agent's tokens by the kind of action that spent them, with the model and effort, and the fleet's sums; each database's size at the night's start and at its end; and the runtime's version. A line skein could not read says unread.
- The plan's and doctor's warning that a lead's messages will be held now reads the lead's permission mode through skein-engine, and a stop or park reads the links in the session's last answer the same way: the CLI reads no transcript of its own. With the Engine down the mode is said unread and the close writes no links line. The Engine's socket is at door 9, so an Engine from before refuses this skein until it is restarted.
- `skein status`, the view and the waiting notices no longer say an agent waits on you while it works: a wait Claude's session list still holds, set before the session's last tool call, reads working. Before, a prompt a subagent answered could read as waiting for as long as the list kept it.
- An agent skein puts to sleep past its `idle_timeout`, or parks to make room or to deliver its notes, is recorded as held by skein, with `idle_timeout` as the reason for a sleep, instead of by the operator, who did nothing. The ledger lines of the Engine's rounds, and of a held note dropped by its rule, name skein too. A hold or a line names a person only for a command a person ran.
- A start or a heavy run that begins to wait on the disk floor now has the Engine prune the agents' folders in that round, instead of up to an hour later at `[disk] prune_floor_every`. The start goes in the next round, and the run as soon as it reads the disk again, once the prune leaves the disk above `[disk] available`. A wait the prune already ran for does not ask for another, so a disk the prune can't free waits for `prune_floor_every` as before.
- **Breaking: the fleets handed to the Engine live in the machine's database, not in a file.** `skein up --watch` starts the Engine and waits for it to answer before it hands the fleet over, and the Engine keeps the fleet in its machine database. The old `engine/fleets.json` in skein's state folder is no longer read: after upgrading, run `skein up --watch` once in each fleet that was handed over. `skein down` takes a fleet off only through the Engine: with the Engine down it refuses, ends 1 and says "the Engine is down: nothing taken off; start it and run down again". With the Engine down, `skein status` says the Engine's list was not read, instead of guessing.
- `skein job` reads a held run's CPU time from its command's own process tree, the one a stop ends, rather than by walking the processes below it. A run with a process whose CPU time the system refuses, such as a sudo step on macOS, or none of whose processes it lists, reads unread and is never called stalled.
- On Windows a session's start event now says the machine was not held awake, and why: there the hold ends with the hook that asks it. Before, it said held.
- On macOS, skein now reads the memory in use, as Activity Monitor's Memory Used counts it, where it said it could not before; the view's memory card shows it.
- A start reads the machine's claude command lines the same way on every system, and is refused, saying so, when they are too large to read whole, rather than going ahead beside a claude it could not see.
- In an unattended state, a question to a person from an agent `ask` names, or from one that reports to no one, no longer holds its session at the dialog: skein records it, tells the agent to carry on with its own default, tells its lead with the `--decides` line that answers it, and keeps it as a record that `skein report` lists until it is answered. A person is sent it only where the state's `tell` lists asks. `ask_mode = "block"` on a state, or in an agent's or a kind's file, lets such a question wait for a person, and a question skein can't record waits too. `skein report` now shows the minutes sessions sat blocked on a person, per phase and config version. An agent that reports to no one has a `[notify]` route to its lead passed over to the next route.
- The stops that hold agents down (a person's stop, an idle stand-down and a park) are rows of the fleet's database, kept by the Engine, and no `stopped.json` is read or written. Nothing is carried over: an agent held down under the old file is not held after this, so stop it again if it should stay down. A plan, a status and the view read the holds through the Engine, and where no Engine has ever run on a machine there are none.
- **Breaking: what a start launched and what `skein run` made live in the fleet's database, not in files.** Each agent's last launched session and each throwaway's kind, parent, team and task are rows the Engine keeps. The old `launch.json` and `instances/*.json` in skein's state folder are no longer read, and nothing moves them over: a throwaway started before upgrading counts against no team's share until it ends. `skein up`, `skein start` and `skein run` bring the Engine up first when it is down, then launch; they refuse only when the Engine can't be brought up, and then say why, launching nothing and writing nothing. A start whose last session can't be read is refused instead of starting a fresh conversation in its place; `--fresh` starts one on purpose. When a session runs but its row can't be written, the ledger line names the session, so it can be resumed by hand.
- `skein log now "<text>" --apply` writes your NOW line, `NOW (<you>): <HH:MM>Z <text>`, as the last line of today's run log on its repo's default branch. You run no git and need no push right: the fleet's worker under the Engine writes it as you, through GitHub, in the order lines were asked for. A line that meets the log moved by another is read and written again, `[runlog] push_retries` times (2 unless skein.toml says, at most 3); past that, or when the forge or a branch rule refuses the write, it says so by name and exits 1. The brief and the stand-down skill now name the command.
- A stand-down, close or park that skein makes on its own, such as asking an idle agent to stand down or closing the pane of a session that has ended, is logged as by skein in the ledger, not by the operator. A person's own stop or park still names the person.
- Which session each agent is, its binding, is a row of the fleet's database, kept by the Engine as it takes in the session's start, and no `session.json` is read or written. Nothing is carried over: an agent bound under the old file is bound again at its next start. A start that reaches the Engine late, after a newer session of the same agent was bound, leaves the newer binding as it is. With the Engine down, status and the view still read each agent's state from Claude's own list or its records, and say its binding's run, step and account are unread.
- When the view's first answer fails, say a busy machine's view taking longer than its budget, the page asks again on its own, as before. When that answer comes in, the page now draws it. Before, it stayed on the error until you reloaded it.
- `skein setup` no longer tells you to open Claude in each clone and accept its trust dialog, since a start marks the folders it starts in trusted itself. The step is printed only when `skein.toml` sets `trust_folders = false`.
- An agent whose context climbs past its warning is now told to its lead by the Engine's own round, once for the climb. The round read no agent's context before, so only `status` showed the climb and no lead was warned in the night.
- The configs an agent is started with, its effective config, its configuration version and which config it started with last, are rows of the fleet's database, kept through the Engine, and no agent's `config/` folder is read or written. Nothing is carried over: an agent running from before shows no config change in the plan, and its config as not stored in status, until its next start keeps one. With the Engine down, the plan, `config show` and the view say the config an agent started with is unread, never the same as now; a start refuses when its config can't be kept. Renaming an agent moves its configs with it.
- The view's page and its fonts and scripts now load even when the view is already building its limit of answers at once. Before, a page opened at such a moment could come back as an error with nothing on it, or draw without its fonts.
- The machine's registry of projects and the time a person's `up` last ran are rows of the Engine's database, and `projects.toml` and `engine/last-up` are no longer read or written; a copy left behind is ignored, and nothing is carried over (run `skein projects add` again, or `skein setup --apply`, for each project). With no Engine ever run, the registry is empty; a command that writes it starts the Engine first, and with the Engine down after it ran the registry is unread, so a plan refuses and says so, never an empty list. The down panel says the last up is not read, and the Engine's gap line counts from its previous run. A session is handed its roster's path when skein starts it, so its hooks never ask the Engine for the registry; a session started before this release has none, so its brief says the roster is unread (naming SKEIN_ROSTER) until the agent is started again, and a session skein did not start has no roster, which is unread. The push gate is answered by the Engine and is not held for it. With the Engine stopped, the view's project list says the registry is unread.
- The view reads each transcript on from where the fleet's record stopped, and writes nothing to the record: the fleet's worker is its one feeder. A status read parses only what a transcript gained since then. On a fleet whose worker is not running, the view reads on from where the worker last stopped, and parses a transcript the worker never read from its start.
- The worker now reads each agent's transcripts into the fleet's record every round, so an item's budget warning and a context warning reach the lead on a night when nobody has the view open. A round reads for at most `[sweep] feed_for` (5s unless set), newest files first; what it leaves waits for the next round, and `skein status` says how many transcripts wait or could not be read, never a spend of 0.
- A first `skein up` or `skein start` after the Engine starts waits for it to make the fleet's database, up to 30 seconds, instead of giving up after 3 and refusing with "context deadline exceeded" on a slow disk or a busy machine.
- Closing the terminal that runs `skein up --watch` or `skein job` now stops it as Ctrl+C does, where before the hangup ended the process at once, wherever it was: the watch ends in order, and a job still waiting for its slot leaves the line. A run started under `nohup` still ignores the hangup.
- skein refuses a database a newer skein wrote rather than reading it wrong. The Engine opens each fleet's database and the machine's at the version its own release knows, and steps an older one forward as it opens it, keeping every row. A database whose version is past that is left as it is, and `skein status` and the view say its rows are unread, naming both versions, never an empty fleet: run the newer skein again to read it.
- A fleet's round that hangs no longer holds the fleet's starts for good. Past `round_limit` in machine.toml's `[engine]` (15 minutes unless set), the worker writes every goroutine's stack to its log and ends, and the Engine runs it again. An Engine whose own socket stops answering (checked every `door_every`, within `door_limit`) ends the same way, and its unit starts it again. `skein status` says when the fleet's worker last finished a round.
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
- **skein builds from public modules alone.** `go install` of skein no longer needs access to a private repo: the owner's shared code it uses comes from go-files and go-run, and `skein version` prints what it printed before (#3448).
- **The disk guard reads free space on Windows and freebsd too.** The free space of the volume skein's state folder is on is now read through go-files on every system it builds for, where before Windows and freebsd left it unread. The fix line printed for a folder others may write quotes a path holding a quote as '"'"' where it printed '\'', which a shell reads the same.
- **The push gate's hold no longer cites a design number.** When the phase cannot be read, the refusal says the push is held until it can, and why, with no internal reference.
- **hold_awake keeps a Linux machine awake too.** With `hold_awake = "while-working"`, a running session holds `systemd-inhibit`'s idle lock, which ends with the session. Where the tool is missing, or logind or polkit refuses the hold (an ssh or headless session), the session starts anyway and its start event says the machine may sleep (#3458).
- **Help text says each rule in plain words.** `skein help` no longer points at design documents by number; the help for team, adopt, config, diff, doctor, plan, status, usage and hook says what holds instead.
- **The view's List says an outside session's own state.** A session outside the roster reads idle, working or unknown beside the outside icon, on the table and on the phone, where it read "outside" for every state; its name no longer carries a second "outside" tag, and one with no description is an "outside session" in its panel as in the List.
- A start's worktree, the roster clone's fast-forward and skein rename's worktree move work again on a machine whose global git config names a config hook (hook.<name>.command), on git 2.54 or later: they read none of the account's git config, so they run none of its hooks.
- **`skein job` and `skein proven` know the Taskfile.** `skein job` sees that `task check`, `task verify`, `task release-mac`, a push through the hook and the heavy browser tasks take their own slot, as it saw the make targets, so it does not wrap them twice; and `skein proven` takes an E2E verdict that names `task verify` as it takes one that names `make verify` (#3450).
- **Breaking: skein's exit codes are seven, the same for every command.** 0 is done (and needs you, and stopped at), 1 failed, 2 usage, 3 busy, 4 not ready, 5 refused and 6 declined. The old 64, 69, 75 and 78 are gone: a wrong command line ends 2, a guardrail that held ends 5, a roster that is not there or does not load ends 4 with the line to type, and `skein check` on a roster with problems ends 1 with every finding printed. `skein plan` and `skein config diff` end 1 where they found a difference, not 2. A script that branched on the old numbers reads these instead: `skein --help` ends on the table, and docs/exit-codes.md says what each code means and what became of each old one.
- **The view's API is under /api/v1.** `skein view` serves every route of its contract under `/api/v1`, such as `/api/v1/projects` and `/api/v1/p/<project>/snapshot`, and the page reads them there. An old path such as `/api/projects` answers 404 with an error that names its route under `/api/v1`; `/healthz` and the pages stay where they were.
- **The ledger is a hash chain.** Each line skein writes to `runs.jsonl` now carries `seq`, `payload_digest`, `prev_hash` and `hash`, chained onto the line before under one hold across processes, so two skeins appending at once never take the same place. The first chained line after older, unchained lines starts the chain at seq 1 (#3442).
- **A stop ends sooner.** `skein stop` and `stop --all` look again every quarter second while an agent stands down, not every 2 seconds, so a clean stop no longer waits out a whole 2-second pause after the session has answered (#3844).
- **The view's API says which bound a request was past.** A window longer than an agent's, a history's or a relations route answers (30 days, or `cleanupPeriodDays` where Claude keeps transcripts longer) is refused with 400 and `"code": "window-cap"`, and a history of more than 2000 buckets with `"code": "page-limit"`. A history of exactly 2000 buckets, refused before, is answered.
- **skein prints through go-console.** Its look, questions, menus, progress and banner come from the shared go-console module now, in skein's own words and colours, so what you read is what you read before, with four small differences: three dots of the geese beside the banner's name are drawn in the action colour where two geese cross, the S of the name is go-console's, a long path in a "would write" row is kept on one line rather than broken at a slash, and each menu says under its title how to answer it on the command line (`--team`, `--file`, `<agent>`, `<command>`). No banner is drawn for a screen reader, as before.
- **send and park answer at once while a round runs.** At the machine cap a watch's round holds the round lock past a minute. A send no longer waits for it: the note is held and the round delivers it. A park waits 5 s, not 20, and says who holds the lock. Reading what runs also asks the launcher about its sessions eight at a time, asks the forge about idle agents' tickets eight at a time, and parses the run log once while it is unchanged.
- **git's writes are recorded.** Each clone, worktree add, copy of ignored files and fast-forward skein makes is now an edge event in the record, under the adapter git/write, as its other outside calls are; a failed one carries its reason.
- **The watch's service calls are recorded.** Each install, removal, restart, start and state read of a project's watch under the machine's service manager is now an edge event in the record, under the adapter service, as skein's other outside calls are; a failed one carries its reason.
- **The brief contract is version 2.** A session's brief now drops what does not fit under its cap and says what it dropped, so the contract between skein, its hooks and the brief moves from 1 to 2. Update the skein plugin and the skein binary together, on every host: a hook still on contract 1 prints the contract-mismatch line, records `contract.mismatch` and drops its events until both are on 2.
- **Building skein from source is a task, not make.** The Makefile and the shell scripts under `scripts/` are gone: `go tool -modfile=tools/task.mod task build` builds `./skein` with the view's page in it, and `task install` puts it in `$GOBIN` (or `~/go/bin`), replacing the old binary in one rename, so a running skein is never left half written. A release is `task release` (#3457).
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
- **A note sent with `--ticket` is counted against its ticket.** `skein send --ticket owner/repo#N` wrote its ledger line with the ticket only when the note's text held the url, so a session a dispatch started read as working on nothing; the line now names the ticket the note carries, from the flag or the text (#1629).
- **`skein doctor` prints the policy floor for a person to install.** Claude's managed settings file for the roster (only its hooks run, telemetry locked off, and bypassPermissions disabled unless an agent of the roster runs in it) and the admin path it goes to. skein writes the file nowhere and never asks for sudo (#1859).
- **Every size is written one way.** The few sizes still in MB or GB (a resume's transcript, the morning report's RAM column, the machine's derived limits) now read MiB and GiB, as the rest of skein does.
- **`[phases.<name>]` is refused where it sets roles, repos, unattended or ask: write them under `[states.<name>]`.** The refusal names the file, the table's line and the new table, and a roster that writes both tables is refused at the old one. A `[phases.<name>]` that holds only rollout is still read. Rename the table in your skein.toml before you upgrade.
- **doctor says who mends a missing access.** After each finding about a git or runtime login, doctor prints `fix:` and whose it is, and `doctor --json` carries it as `fix` (#2486).
- **`skein tui` opens the terminal app.** It takes the whole screen and leaves on q or ctrl+c. Off a terminal it refuses, since there is nothing to draw on.
- **The watch keeps its own log, a file a day, seven kept.** Under launchd or systemd the watch now writes its lines to `watch.log` in the project's state folder itself: a new file starts at midnight, and the six before today's are kept, the oldest removed. The service's own output, a crash trace among it, goes to `watch.crash.log` beside it, and `doctor` names both when the watch is down. A watch installed before this keeps the service's redirect to `watch.log` until `up --apply --watch` installs it again. In a terminal, `up --apply --watch --foreground --log <file>` does the same, and without `--log` the watch prints as before.
- **The release archives carry the view's page.** v0.2.3's archives were built without it, so `skein view` answered "this skein was built without its page". Each release now builds the page and puts it into every binary, and the release checks that the Linux archive's `skein view` serves it before anything is published.
- **The runtime's keys live in `[runtime.claude]`.** `permission_mode`, `cross_session_inbound`, `remote_control`, `chrome` and `plugins` are written under `[runtime.claude]`, at the top of `skein.toml`, a kind's file or an agent's file, and nowhere else. A file that sets one at the old place (`[defaults]`, the top level of a kind's or an agent's file, an `[[agent]]` or `[[kind]]` block) is refused at its line, naming where it goes. Move them when you install this release.
- **A relative XDG folder reads as unset.** skein reads its folders once, as a command starts: an `XDG_STATE_HOME`, `XDG_DATA_HOME` or `XDG_CONFIG_HOME` that is not an absolute path is ignored, as the XDG spec says, and the folder under your home is used, where a relative one used to name a folder under wherever the command ran. On Linux and macOS no folder moves.
- **A roster reads inside a rootless container.** In a Linux user namespace that maps no root, root's folders read as the kernel's overflow account, and skein refused every `skein.toml` and `machine.toml` with "/ is owned by uid:65534". skein now trusts that account on `/` and the folders between `/` and your home, which root owns on the host, and nowhere else: the file, its folder, your home itself and any folder off your home's way are still refused when it owns them, and a folder others may write is refused as before.
- **A few lines of help say it in plain words.** `skein up`, `start`, `release` and `send` say they work inside the checks on a start. What the commands do is unchanged.
- **`[gate] commands` and `[gate] allow_paths` are now `[rules.irreversible]`.** Write `tags = ["bash:git push*"]` and `allow_paths` there; a roster that still sets the old keys is refused, and the gate then holds every push (#3446).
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
- **`skein status` names the agents that spend the GitHub quota most.** Each agent skein starts now finds skein's own `gh` first on its PATH, a link to skein that counts the call, REST and GraphQL apart, and then runs the real `gh` exactly as asked. `status` lists the three agents of the project with the most calls in the last hour. A call skein cannot count still runs, and says on stderr that it was not counted (#3586).
- skein wait: an agent asks to be told once, in its inbox, when a CI run ends that is not a pull request's own: a run by its id (even one that ended before the ask), or the first run on a tag or branch. A running watch reads it, and a forge it cannot read is said and tells nothing.
- **An agent's `gh` is kept to its share of the hour, and never polls.** Through skein's `gh`, a `gh api` read is asked to keep its answer for a minute, so a loop of the same read is answered from `gh`'s own cache. An agent past 500 calls in the last hour is refused, naming the share it reached, and so is any call that waits on GitHub by asking again and again (`gh run watch`, or `--watch` or `--interval` on any command); each refusal is listed in the morning report's refusals. machine.toml's new `[forge]` table sets `share` (0 for no bound) and `cache` (`"0"` for none). A share skein cannot read lets the call run (#3586).
- **`skein doctor` warns of a folder two rosters claim, and `remove` and `prune` keep it.** A copy of a roster checked out elsewhere under a registered project's name, or two rosters given one `home`, is one warning naming both roster files and the fix. A project's folder whose owner is no longer in the registry is one warning, with the `skein projects add` line that brings it back. `remove` and `prune` delete nothing of a project's folder in skein's state unless they run from the roster registered under that project's name, and say whose it is.
- `skein plan` and `skein up` print a missing login once, at the top, in the words `skein doctor` uses, and each start it holds back says `see git: acme/shop` instead of repeating it. `skein start` still refuses with the finding itself.
- `skein tui` takes its keys from one table: `?` opens and closes a help overlay that lists the keys the screen takes, and q and ctrl+c still quit.
- **`skein plan` shows each running agent's changed keys.** After a roster edit, plan prints one line per key that differs from what a running agent was started with, such as `builder-2: model vendor-a -> vendor-b, applies at its next start`, and ends with exit 2 as for any other difference. An agent whose config did not change, or that is not running, gets no line, and the dry run still writes nothing (#1766).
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
- **A folder skein cannot place is refused, never guessed from its spelling.** When a start, a stop, adopt or the roster check meets a folder it cannot resolve (a loop of links, a folder it may not read, or a `..` over names not made yet), it now says so and leaves things as they are, instead of reading the path as written and possibly writing somewhere a link later points (A-05, #3519).
- **A worktree add refuses a main clone whose config names a program.** Before skein adds an agent's worktree it reads the main clone's own config, and its worktree's, and refuses one that sets a filter driver, a merge driver, a credential helper or a hook of git's config, naming the key: an agent that wrote one there would have had it run on the next start. A fetch now also refuses a clone's own url.<base>.insteadOf, an http proxy or any credential key (#3518).
- **A fresh clone's push runs the hooks its repo holds.** skein arms each repo's git hooks in the clones it makes, from origin's default branch: a folder of the repo, or the one `[repos."owner/name"] hooks` in skein.toml names. A hook manager is read, never installed, and `none` turns it off. `check` and `doctor` are red, naming the agents, for a clone whose pushes run none of its hooks (#3482).
- **The skein.toml that `skein init` writes points at the README.** Its first line named a design page that is not shipped; it now names the README's "How it works" section.
- **Every git skein runs is held to what it was asked to do.** A read of an agent's worktree, a fetch, a clone, a worktree add and the roster clone's fast-forward take none of the GIT_ variables skein was started with, and run no program a repository's config names: no hook, filter, pager or fsmonitor. A fetch or clone logs in with the account's own credential helpers alone (#3541).
- **skein job says when it could not set TMPDIR back, or let go of a slot it could not record.** A run whose TMPDIR could not be restored after it ended, or a slot whose release failed after its holder could not be written, now names that error beside the run's own instead of dropping it. The rest is lint debt in the core packages, with no change to what skein does (#3539).
- **`skein job stop` ends your own run.** From an agent's session it stops that agent's own heavy-job runs at once and refuses another agent's, naming whose it is; from a terminal it lists the runs it would stop, and `--apply` stops them. Not new in v0.2.3: it came earlier and no entry said so (#413).
- **A `[jobs]` entry in machine.toml can leave commands out with `except`.** A command an `except` pattern matches takes no slot of that job, even where its `commands` match. Also not new in v0.2.3 (#433).
- **Two launcher messages no longer end in a ticket id.** The claude launcher's word for the sessions it holds outside skein, and the Superset layouts' cost lines in doctor and plan, now end where their sentence does, without an internal reference a person running skein could not follow (#3571).
- **The home-server runner's workspace warning ends where its sentence does.** When a project has no home-server runner workspace of its name, plan and doctor say so without an internal ticket reference a person running skein could not follow (#3571).
- **skein builds for Windows again.** The heavy-job slots take their lock and `skein down` ends a watch on Windows as well as on Unix; the build check now builds and vets windows on amd64 and arm64, so a Unix-only call cannot slip back in.
- **Sizes are labelled in the units skein counts them in.** skein has always counted memory and disk in powers of 1024 and labelled them MB and GB. They now read MiB and GiB, as in "64 GiB" and "150 MiB short of the 6G floor", in plan, doctor, capacity, adopt and prune. A figure of 10 GiB or more drops its decimal: "44.2 GB" reads "44 GiB". A tiny transcript reads as its bytes ("3 B") where it used to round up to "1 KB". machine.toml reads sizes as before: 64G, 64GB and 64GiB are the same figure (#3532).
- **Each archive's THIRD_PARTY_NOTICES carries every notice and licence file of the modules skein links**, not only the one licence per module it held before. A NOTICE file that Apache-2.0 asks a redistribution to carry, and the second licence of a module under two, are now in it (#3532).
- **The view's capacity plan says when the project registry cannot be read.** A registry refused or unreadable left the plan with no roles and no reason; it now lists the roles as unread, with the error.
- **The watch's login service goes through go-proc/service.** `up --apply --watch` installs the watch, `down --apply` removes it, and a restart after an install kickstarts it once more where macOS's code signing refused the first spawn, all through one library that speaks launchd's commands. `skein doctor` gives the watch's unit as not installed, stopped, running or failed, with a failed one's reason. The plist and the view's socket agent are as before.
- **A stopped hatch run ends with everything it started.** When skein stops `hatch hook arm` or `hatch hook armed`, because it reached its minute or its command was cancelled, every process hatch started ends with it. Before, only hatch was ended, and on Windows the stop itself failed and skein waited five seconds first (#3458).
- **The push gate holds every shell tool.** A push through Monitor is held exactly like one through Bash, and a PowerShell command is refused by name in every phase, since skein cannot read one yet: run it through Bash (#3458).
- **A roster or machine.toml another account can write is refused.** skein names the file and gives the fix as commands. A group that is the account's own still counts as the account, including one that systemd's userdb answers for, so a stock Debian or Ubuntu home at umask 002 reads its own files (#3548).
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
