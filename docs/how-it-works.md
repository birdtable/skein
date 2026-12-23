# How skein works

## One file per concern

`skein.toml` holds the roster and the project's `[defaults]`. What a kind of agent runs with
(its model, effort, MCP servers, permission mode and allow rules) goes in
`kinds/<kind>.toml`, and one agent's exceptions in `agents/<name>.toml`. The machine's own
limits are in `~/.config/skein/machine.toml`: how many agents may run, the memory and disk
floors, and the heavy-job slots. Instructions are Markdown beside each file: `skein.md`,
`kinds/<kind>.md`, `agents/<name>.md`. Every file is optional; skein ships starter kinds
`builder`, `e2e`, `lead` and `reviewer`. `skein agent show NAME` prints what an agent gets
and where each value came from. [Configuration](configuration.md) says what each key does.

## Guardrails on every start

A start is checked against the cap, its team's share, its kind's maximum, the project's
phase, the machine cap, free memory, free disk and the Claude account's usage, in that order.
A start that doesn't fit is queued, never forced, and the plan says why; `skein agent` names the limit
that holds it, `skein.toml`'s cap or the machine's. Each team's share is of `skein.toml`'s cap, so
where that cap is below `machine.toml`'s, `skein fleet start -n` and `doctor` say so, with the seats each team gets
under both. An agent idle at its
prompt can be parked to make room: closed with its worktree and conversation kept, and resumed
by its next start.

An agent idle at its prompt waits for its next note on one read held open at skein-engine: it asks
nothing while nothing comes, and the note answers the read and wakes it. Every 30 seconds it looks
at its own files as well, and with no Engine to ask it looks every 2, so a note is never lost.

## Status is the runtime's own

Whether an agent is working, idle or waiting on you comes from Claude Code itself: its hook
events, then `claude agents --json`, then its session records. `skein agent` reads the hook
events from skein-engine, so with none running it goes by the list and the records, and it and
`skein fleet start -n` say so. What skein can't read is shown as unread, never guessed.

## Stopping is a stand-down

`skein agent stop` asks the agent to finish, commit and push, and closes the session only when the
tree is clean and pushed. A refused stop says what is unsaved. skein never kills a session.
With the Engine down, `skein agent stop` asks for the stand-down itself, ends the session once the
tree is clean and pushed, and says its lines are not recorded.

## The Engine

`skein-engine` is one program per user, run by the login service: launchd on macOS
(`dev.skein.engine`), a systemd user unit on Linux (`skein-engine.service`). `skein fleet start --apply
--watch` writes its unit, loads it and puts the fleet on its list. The Engine runs each listed
fleet's rounds in its own process, a loop a fleet, with the PATH, HOME and config home of the
shell that ran `skein fleet start`. A fault in one fleet's loop ends that loop alone, and a loop that ends runs
again while its fleet is listed. `SKEIN_ENGINE_LOOPS=worker` in the Engine's environment runs each
fleet's rounds in a worker process instead, to measure the one against the other. `skein fleet stop --apply` takes the fleet off the list, then stands its agents down.

The unit runs the `skein-engine` in the folder `skein` is in, and never looks for it on
`PATH`; where it is not there, `skein fleet init` and `skein fleet start --apply --watch` say so by name.
Each fleet's record is a DuckDB database in skein's state folder, written through one writer,
and the machine has one of its own.

**When the Engine is down.** A person's `skein fleet start`, `skein agent start`, `skein agent run`, `skein agent pause` or `skein agent send` hands its round
to the Engine, and starts the Engine where it does not answer: through its unit where one is
installed, else the `skein-engine` beside `skein`, which then runs on its own and is not kept
up at login. That command says so, with `Engine started (0.8 s)` once it answers, and `skein doctor` says it while it runs that
way; `skein fleet start --apply --watch` installs the unit, stopping that Engine first so the unit's is
the one Engine. Where an Engine runs under a unit, `skein fleet start --apply --watch` hands its fleet over and
leaves the Engine as it is, saying so where this shell's unit differs; `skein engine restart`, a
person's, loads the new one, and an agent's session is refused any load, unload or run again of
the Engine. A command refuses only where the Engine can't be brought up within 30s, or at once
where the program it started ends before it answers and no other Engine is coming up: it ends
not ready (exit 4), saying what failed and `skein engine start`, which shows what it
starts and asks at a terminal, and takes `--apply` where there is none. On macOS a reload
that meets launchd while the old Engine is still going away (`launchctl bootstrap` exits 5 or 37)
is tried again after a wait, five times over about 15 seconds, and one that still fails says
whether launchd holds the Engine or nothing runs it. The unit's KeepAlive restarts an Engine
that was loaded and ended; one that was never loaded has nothing to restart it until your next
login or `skein engine start`. Command by command:

| Command | With the Engine down |
|---|---|
| `skein fleet start`, `skein agent start`, `skein agent run`, `skein agent pause`, `skein agent send` | starts the Engine, then hands it the round; a dry run says it would start it |
| `skein data backup --apply` | starts the Engine, which alone opens the databases; without `--apply` it says so and ends failed (exit 1) |
| `skein fleet report`, `skein fleet usage`, `job history`, `skein data export --apply`, `data`, `data restore` | a person's starts the Engine, since only it opens the databases that hold the past, and says so in one line on stderr, which `--json` leaves out: `Engine started to read usage (0.8 s)`. Where it can't be started, `skein fleet report` and `skein fleet usage` say why on stderr, print the rest with the Engine's part unread and exit 0; `job history`, `export` and `data` have nothing else to print and exit 4 |
| `skein agent stop` | starts no Engine: it asks for the stand-down itself, ends the session once the tree is clean and pushed, and says its lines are not recorded |
| `skein fleet stop` | as `skein agent stop`, for every agent; the fleet stays on the Engine's list, and it says to run it again once the Engine is up |
| `skein agent send --held` | refuses (exit 1): the agent's held notes are in the Engine's inbox, which can't be read |
| `skein fleet history --check` | starts no Engine: the ledger is unread, and it ends not ready (exit 4) |
| `skein agent` | starts no Engine: it reads Claude's list and records, and says the Engine is down and what is unread only while something needs it: an agent runs, is queued, fell or can't be read. One line says how it last stopped, where it has run here. An agent with no session reads exited or not started by its transcripts: a hold or a waiting start is in the Engine's databases alone |
| `skein fleet start -n`, `doctor` | start no Engine: they read Claude's list and records, and say the hook events are unread; `doctor` names the stopped Engine |
| `skein engine start` | shows what it starts and asks, at a terminal; `--apply` starts it with no question |
| an agent's own command, `skein engine logs` | never starts it; an agent's `skein fleet report`, `skein fleet usage`, `job history`, `data` or `skein data export --apply` says the past is unread and ends not ready (exit 4) |
| a tool call in a session skein started | refused, saying skein's Engine isn't running and how a person starts it; a prompt and a stop are never refused |

**When the Engine is up but slow.** A slow Engine is not a down one. "Up" is read from the
Engine's lock, which it holds for as long as it runs, never from how fast it answers. A tool
call's hook waits for the Engine's answer for a second, a closed guard's until half a second
before its own limit. If no
answer comes and the Engine is not down, the plain tool-call hook answers alone from local
files: the kill guard, the GUI guard and the heavy-job slot still deny, and the messages' rate
and held guards let the call through, since they need the Engine's counts. The same holds when
the Engine answers that it speaks another release's door, as it does for a moment while a new
skein is installed, or that it doesn't answer hook questions at all, and when the call to it
fails some other way. Its record is kept as an unsent file, marked `answered_alone_ms` with how
long the Engine was waited for and `reason_code` with why, and the Engine takes it in once.

**When the Engine is restarting.** An Engine holds its lock from before it listens until after
its socket closes: starting, it opens its databases first; stopping, as an install's swap
stops it, it ends its workers and closes its databases last, which can take tens of seconds.
A tool call that finds the socket closed while the lock is held waits for the Engine to come
back, asking again every quarter second for up to 10 s from the call's start, and a call that
finds the Engine down asks once more after half a second, since a swap leaves a moment when
neither Engine holds the lock. A planned restart says so for as long as that moment lasts:
`skein engine restart`, a `skein fleet start` that starts the unit again and an install's swap the login unit
brings back leave a mark, `engine/restarting.json` in skein's state folder, and while it is
there a tool call waits as above though nothing holds the lock, and so does every `skein`
command that takes `--apply`, the `skein engine` ones aside. The Engine that comes up takes the mark out, as does a restart that failed, and one two minutes
old counts for nothing. An Engine stopped on purpose leaves none. An Engine that answers in that time answers the call. One that
doesn't refuses it with `engine_restarting`: "skein's Engine is restarting and didn't answer
in 10 s, so this tool call is refused and nothing ran. Nothing needs starting: try the call
again in a minute", so an agent asks a person only when the Engine is stopped. The plain
tool-call hook's limit is 12 s to hold that wait.

Only the hooks that need the Engine refuse instead, and they are one list in the code
(`needsTheEngine` in `internal/hook`): the closed guards, gate and ask, since a push or an
answer past them can't be taken back. They say "skein's Engine is running but didn't answer
in 40 s, so this tool call is refused and nothing ran. Nothing needs starting: try the call
again." Where the lock can't be read, the refusal says so and to try again. A down Engine, a
fleet never set up on this machine and a tool call that can't be read refuse every tool call.
`skein doctor` says how many tool calls in the last hour went ahead without the Engine's
answer and how many were refused for want of it, by token.

Each such refusal ends with one line in the form every failure takes, `reason: <token> ·
retry: safe|no|after N s`, so a script can read it; who to tell is in the sentence, never in
the retry. The tokens are one set, in `kernel/reasons`, with a command's own, which
[exit codes](exit-codes.md) lists. These are the hook's:

| token | when | retry |
|---|---|---|
| `engine_down` | nothing holds the Engine's lock | no |
| `engine_rested` | the same, and its last run stopped by itself since nothing needed it | no |
| `engine_restarting` | it held its lock, or a planned restart left its mark, and it took no call for the whole 10 s wait | safe |
| `engine_slow` | it is up and gave no answer in time, or the call to it failed | safe |
| `engine_unread` | no answer, and its lock couldn't be read | safe |
| `door_mismatch` | it and the hook are of two releases | no |
| `not_set_up` | the fleet has no database on this machine and was never set up here | no |
| `event_unread` | the tool call itself couldn't be read | no |

Each tool call refused that way also keeps one unsent `guard.decision` line: guard `engine`,
the deny, its token as `reason_code`, and the entry it came through. The Engine takes those
lines in once it answers, so refusals while it was down can be counted.

**Coming back.** The service manager starts the Engine again when it dies, and leaves it
stopped after a clean exit. `[engine]` in machine.toml changes that: `restart_pause` is the
one pause before each start again (`"60s"` unless set, at least `"5s"`), and `restart =
"off"` leaves a dead Engine stopped until the next login. `skein fleet init --apply` writes both
into an installed unit. A fleet's worker that ends is run again by the Engine after
`worker_restart_gap` (`"10s"`), doubled for each other end in `worker_restart_window`
(`"30m"`); one that ended `worker_restart_max` (5) times in it is held, said once in the
Engine's log and by `skein agent`, until a person hands its fleet over again with
`skein fleet start --apply --watch`, which counts its ends anew and leaves every other fleet's worker as
it is, or the Engine starts again. An agent's hand-over of a held fleet is refused.
`job_history_days` is how long the Engine keeps `skein job`'s runs, which `skein job history`
reads (90 unless set, at least 1). `http_hook` has tool calls
asked over http (below). Starting the Engine at boot with nobody logged in is yours to set up:
a login item on macOS, `loginctl enable-linger` on Linux.

**Tool calls over http.** Each tool call starts a small program that asks the Engine about it.
With `http_hook = 48417` (any free port from 1024) under `[engine]` in machine.toml, Claude
Code asks the Engine itself, on 127.0.0.1, and starts none. It is off unless set. To turn it on:
set the port, start the Engine again, run `skein fleet init --apply`, and start each agent again.
`skein engine` and `skein doctor` say whether it is on. A session asks this way only where its
Claude Code is 2.1.295 or later, it runs on this machine, its Bash sandbox is off, no setting
limits http hooks and the Engine is up as it starts; any other starts as before, and its start
says why.

What it costs, so you can choose:
- A tool call no Engine answers is refused, always. An Engine that is starting again takes the
  call once it holds its lock, and answers it when it is open. Before that, and where it opens too
  slowly, the refusal is Claude Code's own, which does not say the Engine is restarting. Where
  the Engine is only slow, it answers a plain tool call alone from local files, as the program would.
- **Leave it off where other accounts you don't trust use the machine.** Claude Code does not
  check who answers at the port. While the Engine is down another account can take the port,
  read a session's token there and let its tool calls through.
- A session's token is in its settings file, which only your account can read. The agent can
  read it too, and it speaks for that agent alone, at this port alone: it can ask whether a tool
  call would be let through, and each call it asks about goes in that agent's record and counts
  toward its limits. It gives no command and reads no fleet.
- The token is not taken back when the session ends: it holds until `engine/hook.key` in skein's
  state folder is removed and the Engine starts again, after which each agent that asks over
  http needs a new start.
- A port you change or remove reaches a session at its next start. Until then it asks at the
  old one, so start the agents again after the Engine.

**A hung Engine or round.** A fleet's round that runs past `round_limit` (`"15m"` unless set, at
least `"1m"`) writes every goroutine's stack to the worker's log and ends the worker, which the
Engine runs again. The Engine asks its own door "are you up" every `door_every` (`"1m"`, at least
`"10s"`), and one that does not answer within `door_limit` (`"30s"`, at least `"5s"`) ends the
Engine the same way, stacks in its log, for its unit to start again. Each is an `[engine]` key in
machine.toml, a time in whole seconds. `safety_round` is another: how often a fleet's worker runs
a round that nothing it was told started (`[sweep] every`, `"1m"`, unless set; `"off"` for none).
`silence_read` is how long a working agent goes unheard before it is read (`"2m"` unless set; `"off"` for never), and `audit_read` how often what the events said is held against Claude's own list, to count any that never came (`"6h"` unless set; `"off"` for never). `skein agent` says when the fleet's worker last finished
a round.

**Where a worker's memory goes.** `worker_profile = "<folder>"` under `[engine]` in machine.toml, or `SKEIN_WORKER_PROFILE=<folder>` in the Engine's environment (which wins), makes each worker write its allocation profile into the folder as each round ends (`allocs-<time>.pprof`, the last 5 kept); unset, it writes nothing. Two profiles a round apart give that round: `go tool pprof -sample_index=alloc_space -top -base <earlier> <skein binary> <later>`.

**Slow work beside the round.** Work that walks a tree, the Engine's prune of the agents'
folders, runs beside a fleet's rounds in its worker, never in one: the round that finds it due
takes the machine's one prune (a lock in skein's state, so one fleet's worker prunes for all,
and a prune that dies lets it go with its process), starts it, and goes on. It runs one at a
time, under its own bound, `round_limit` again, which stops it and never ends the worker: it
keeps the weights it walked, and the next round prunes on from them. Its mark is written when it
ends, so a prune stopped at its bound or ended with its worker runs again at the next round.
Each delete takes the fleet's turn. `skein agent` says a prune its fleet's worker runs, and
since when, and `--json` carries each piece's last run under `background`.

**The Engine's own run.** The Engine's door answers `GET /engine-run` with since when this run
has been going, whether the login service started it or a person did by hand (a run by hand does
not come back at login, so the answer says `at_login: false`), and its last downtime: from when
the run before it was last known up to this run's start. The first run the machine's database
holds has no downtime.
The same answer carries `databases`, each database the Engine holds open, the machine's first and
then each fleet's, read at the ask: what DuckDB holds of it in memory by DuckDB's own tag
(`duckdb_memory()`), its temporary files (`duckdb_temporary_files()`), and its file and its
write-ahead log on disk. The reads go through a connection of the pool, never the writer. A value
not read is null with why in `unread`, never 0. `go_memory` is the Engine's own Go heap in use and
all the Go runtime took from the system; DuckDB's memory, allocated in C, is in neither.
`cost` is what the Engine process has spent since it started: its CPU time, what its heap was
given, its collector's CPU as the Go runtime estimates it, and its calls into C, DuckDB's among them.
`processes` is the Engine and each process it started, by footprint (the figure `footprint -p`
gives, which counts what the process holds) beside RSS (which also counts memory freed and not
taken back); a worker tells the door its fleet and its Go heap every 15 seconds (`POST /engine-worker-memory`),
and a worker that has not told says so. With its heap a worker tells its last 20 `rounds`, each
measured from its start to its rows sent, with no timer of its own: when it ended and why it ran,
its wall time and CPU time, what its heap was given, its collector's CPU, each step's wall time
(`repairs`, `reading`, the roster read again among it, `turn`, `apply`, `feed`, `skein fleet report`, `rows`;
a step run twice in a round counts once with both times), and its asks of the Engine for the ledger and the lines they
handed back. The CPU, the allocations and the asks are the process's, so a Command the worker
served in the round counts in it. A CPU time this build does not read is null, with why in
`unread`. `skein agent` reads its fleet's worker's rounds from here and says them in one line,
`worker 14 rounds in 10m0s, 6% of a core; a round 210 ms (reading 120, feed 40, apply 30), 2.0 MB
allocated; worst round 640 ms with 3100 ms cpu, p90 260 ms`: the rounds' CPU over the span from the
first one's start to now, and a round's mean wall time, its three longest steps and its bytes
allocated, then the worst round's wall time and CPU and the p90 of the wall times, the burst the
mean hides, with `cpu unread` where a round's CPU was; `--json` carries them under `cost`. With the Engine down it says no cost.
A fleet's loop that runs inside the Engine is listed too, `role` `loop`, with the Engine's pid, its rounds and no
memory of its own, which is in the Engine's figure. Its times and steps are its own; its CPU, allocations, asks and
processes are the whole Engine's over the round, other fleets' and the tool calls' among them, so the line ends
`cpu, bytes and processes are the whole Engine's` (`shared` in `--json`). A round that
failed keeps why in `failed`; it planned and applied nothing and wrote no `watch` line. While the
last rounds fail, status says so in a line of its own, `the fleet's rounds fail: the last 3, since
<time>: <the last reason>` (`failing` in `--json`); the worker says a reason once, and again only
when it changes, and from the third failed round in a row tells the roster's top agents once a
spell, closing no other notice. `routes` is the door's calls by route and by asker, the
command that made them (its words alone, never a flag or an argument), with the last minute's calls,
the total, and the mean and longest time; askers past 32 for a route count as `other`.

**A worker's Go memory.** This is a worker process's alone (`SKEIN_ENGINE_LOOPS=worker`): a loop in the
Engine shares the Engine's heap, and sets no limit on it. A fleet's worker holds its Go heap to a soft limit, so the collector hands
back what a first read of every transcript took. The limit follows the worker's live heap: four times
what the last collection kept, read again every 15 seconds, and never below 64 MiB; before its first collection it holds none. A limit near the
live heap saves nothing and costs CPU, because the collector runs without end against it while a
round allocates. `worker_memory` under `[engine]` in machine.toml fixes the limit at a size (`"1G"`,
at least `"64M"`), and `"off"` sets none. `worker_gc` is the collector's GOGC percent (Go's own 100
unless set, at least 25). A worker reads both as it starts, and `GOMEMLIMIT` or `GOGC` in its
environment wins over them. `skein engine` shows each value with where it came from.

**A fleet's keeping state.** The Engine's door answers `GET /engine/keeping` with each fleet on its
list: `kept` since the time its worker started, or `held` since the time it was held after N ends
(the Engine holds a worker that ended `Most` times within its window, and no agent queued for that
fleet starts until a person hands the fleet over again with `skein fleet start --apply --watch` or the Engine starts again), and when its last round
finished, left out where none is read. engine.log says a held fleet in the same words. A fleet the
Engine was never handed is not in the answer: the CLI lists those from `fleets.json`.

**One worker a fleet.** Every fleet has the same kind of worker, and one at a time. A fleet handed
over with `skein fleet start --apply --watch` has it from then on; any other gets it with its first `skein agent start`,
`skein agent send` or other command that acts, and keeps it until the Engine stops. The worker sleeps until the
Engine hands it a command, and the Engine tells it when the fleet is handed over: it makes rounds
only from then until `skein fleet stop` takes the fleet back, which ends the worker, so a fleet nobody
handed over is never reconciled. The Engine tells that fleet's leads so once, after 3 minutes, while
their sessions run, and `skein agent` says it while an agent is up. Such a fleet's
commands each run from the roster and in the environment of the shell they were typed in; a fleet
handed over runs them in the environment it was handed over with. A worker is replaced only when its
fleet is handed over from another roster file or environment than the worker runs with.

**The Engine's background jobs.** The door answers `GET /engine/jobs` with one row for each
database's writer (the machine's, then each owned fleet's, named `writer skein`) and one for the
intake lane below it, which the history's intake and the sweep share: busy with what and since when
(left out while idle), the writes waiting and how long the oldest has waited, and how long its last
transaction took (left out before it has run one). A database that does not say what its writer does
is a row with `unread` and the reason, never idle. Each listed fleet also has a `measures` row
with `last_at`, when the world its watch last kept was read, or `unread` where none is kept: it has
no queue, so no waiting count. `hook_p99_ms` is left out: the Engine holds no
hook timings yet, so the answer does not say 0.

**What `skein engine` prints.** With no command it reads the Engine's own run, each fleet's keeping
state and its background jobs from its socket and prints the Engine's state in plain words: since when
it runs (hh:mm local), how long it took to answer, one line a fleet (its last round's age in s or min, then when it was last used and by whom (a caller other than its own worker, or that none has since the Engine started) or,
for a held fleet, when it stopped keeping it, after how many ends and the line that starts it again), one line a background job (busy
with what since when, what waits for it and how long the oldest has waited, how long its last unit
took), what waits for room, the hook's p99 (from the door's own table; `unread` only where it has answered no hook call yet), and one line
a database after the Engine's own Go memory (its memory, temporary files, file and log, then its four
largest memory tags). A part the
Engine did not answer says `unread`, never 0. `--json` gives `since`, `answer_ms`, `fleets`, `jobs`,
`hook_p99_ms`, `waiting`, `databases`, `go_memory`, `cost`, `processes` (a worker's with its last
`rounds`) and `routes`, null where unread. With the Engine down it prints one line,
`skein engine start`, and ends not ready (4). An agent reads it too, the hub
first: the read changes nothing. `start`, `stop` and `restart` stay a person's, and an agent is
refused them.

**The Engine stops when nothing needs it.** With no login unit installed, the Engine stops by
itself once nothing has needed it for `rest_after` under `[engine]` in machine.toml (`"5m"` unless
set, `"10s"` at least).
What needs it:

- a live session of any agent, in any fleet on the machine, since its hook asks the Engine at every
  tool call and never starts it;
- a start that waits, for room, memory, an account's reset or anything else;
- a timer or a wake that would start, wake or retry an agent;
- a `[[probe]]` of a fleet it owns, which it runs for as long as machine.toml names it;
- what a fleet's worker would still do by itself, as its last round said: an agent that fell and is
  started again later. One `[sweep] restart_max` holds waits for a person, so it does not count;
- a command that waits for its answer, or an open view;
- work of its own: a backup, an export, a sweep, an event not stored yet, a `skein job`.

What it can't read counts as needing it: a session that names no process, or a fleet whose last
round failed. As it stops, a call that comes waits while it looks once more, so a start queued at
that moment keeps it up; a call it no longer takes finds it down, and an Engine started then waits
for the old one to close. An agent parked or stopped with nothing to come does not keep it up.

Each fleet's ledger gets a `rested` line, and the next command that needs the Engine starts it. A
tool call never does: one that comes after such a stop is refused with `engine_rested`. `skein
engine` says whether start at login is on. It and `skein agent` say how a running Engine was
started (at login or by hand) and what keeps it up or when it will stop, or how it last stopped.

The start after such a stop reads no fleet at once: nothing of any was alive, no start waited and no
timer was set. Each fleet is read at its first event, or at its safety round. It is read at once
where something moved while the Engine was down (its config, a line of its ledger, a session), where
any of that can't be read, and after every other end of the Engine: a person's stop, a crash, or an
upgrade.

An Engine its login unit started never stops by itself, and with the unit installed every start
goes through it, a command's too: `skein fleet start --apply --watch` on a Mac installs it, so there the
Engine stays up. Windows has no login unit, so there it always may stop.

**Start at login.** `skein engine disable --apply` stops the Engine starting at login, and `skein
engine enable --apply` turns it back on. Neither starts or stops it now. On Linux `skein fleet init` and `skein fleet start
--watch` leave a disabled unit disabled, and start it when they need the Engine, writing it again
first where it differs.
On macOS disable removes the unit's file, so skein keeps your choice in its state folder until you
enable it again.

**The Engine's log.** The Engine started by its unit or by skein writes its log to
`engine/engine.log` in skein's state folder, a new file at local midnight, the old ones beside it
named for their day. `log_keep` under `[engine]` in machine.toml is how many files it keeps,
today's among them (7 unless set, at least 1, which `skein fleet check` holds). What the process prints
before its log takes over, or a crash's trace, goes to `engine/engine-panic.log`, which `skein
engine logs` names when it holds anything. A unit written before this logs to `engine.log` itself
until `skein fleet init --apply` writes it again. Every line of the Engine's log, of a fleet's `watch.log` and
of its `watch.crash.log` starts with its time in UTC, `2026-12-11T23:28:15Z`, so a fault is dated
by the line and not by the file's mtime.

## Where skein keeps things

| What | Where |
|---|---|
| the machine's limits | `~/.config/skein/machine.toml` |
| skein's state folder | `~/.local/state/skein` (`$XDG_STATE_HOME/skein` where that is set) |
| the machine's database | `_machine/machine.duckdb` in the state folder |
| a fleet's database | `<fleet>/fleet.duckdb` in the state folder, one per fleet |
| an agent's scratch | `<fleet>/agents/<agent>/scratch` in the state folder |
| what the Engine measures again on each pass | `<fleet>/` in skein's cache folder, `~/.cache/skein` (`$XDG_CACHE_HOME/skein` where that is set): the agents' folders' weight, `agents-disk.json`, and the world a watch's round read, `observed.json`, with what the ledger answered that round of each agent, which send, start and a `skein fleet start` the Engine's worker applies plan from while it is a few seconds old and the ledger has moved no further, asking the Engine only for the lines past it; and how far its history is taken in, `intake.json`, which `status --json` carries; a file lost there reads as not measured until the next pass writes it again |
| an agent's worktree | `~/.local/share/skein/<fleet>/agents/<agent>`, unless the roster names another folder |
| the Engine's socket | in the run folder (`$XDG_RUNTIME_DIR`), else a temp folder of skein's own; its path is written in `engine/socket` in the state folder, where every command reads it |
| the Engine's log | `engine/engine.log` in the state folder, and `engine/engine-panic.log` for what it printed before its log took over or a crash |

## Root and credentials

skein never runs as root, and holds no credentials. It uses the git, gh and Claude logins
already on the machine and never prompts for one.
