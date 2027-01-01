# How skein works

## One file per concern

`skein.toml` holds the roster and the fleet's `[defaults]`. What a kind of agent runs with
(its model, effort, MCP servers, permission mode and allow rules) goes in
`kinds/<kind>.toml`, and one agent's exceptions in `agents/<name>.toml`. The machine's own
limits are in `~/.config/skein/machine.toml`: how many agents may run, the memory and disk
floors, and the heavy-job slots. Instructions are Markdown beside each file: `skein.md`,
`kinds/<kind>.md`, `agents/<name>.md`. Every file is optional; skein ships starter kinds
`builder`, `e2e`, `lead` and `reviewer`. `skein agent show NAME` prints what an agent gets
and where each value came from. [Configuration](configuration.md) says what each key does.

## Guardrails on every start

A start is checked against the cap, its team's share, its kind's maximum, the fleet's
phase, the machine cap, free memory, free disk and the Claude account's usage, in that order.
A start that doesn't fit is queued, never forced, and the plan says why; `skein agent` names the limit
that holds it, `skein.toml`'s cap or the machine's. Each team's share is of `skein.toml`'s cap, so
where that cap is below `machine.toml`'s, `skein fleet start -n` and `doctor` say so, with the room each team gets
under both. An agent idle at its
prompt can be paused to make room: closed with its worktree and conversation kept, and resumed
by its next start. One whose own session record says busy is never paused, whatever its hook
events say.

A one-shot check the session set for itself (`CronCreate`, not recurring) does not ring while its
session is closed. If its session isn't running at its time, skein holds one note with the check's
prompt and when it was due. A stand-down or a stop drops it, and so does `CronDelete`. skein reads
the last day's events, so a check set more than a day ahead is not sent.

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
With the Engine not running, `skein agent stop` asks for the stand-down itself, ends the session once the
tree is clean and pushed, and says its lines are not recorded.

## The Engine

`skein-engine` is one program per user. `skein fleet start` or `skein agent start` puts the fleet on
its list, and `skein engine enable` has the login service start it at login: launchd on macOS
(`dev.skein.engine`), a systemd user unit on Linux (`skein-engine.service`, which systemd shows as "Skein Engine"). The Engine runs each listed
fleet's rounds inside itself, a loop a fleet, with the PATH, HOME and config home of the
shell that ran `skein fleet start`. A fault in one fleet's loop ends that loop alone, and a loop that ends runs
again while its fleet is listed. No fleet has a process of its own: the loops run at the
Engine's priority and in its memory. The stop or pause that
leaves no agent running or queued takes the fleet off the list; one agent left up, over unsaved work
too, keeps it there. An agent's start that puts a fleet on the list leaves the agents nobody asked
for off, and `skein agent` says why; `skein fleet start` starts them.
It also starts the agents `skein engine stop --pause-first` paused, on demand or not. An agent
paused for anything else stays off until its own start or a note.

The unit runs the `skein-engine` in the folder `skein` is in, and never looks for it on
`PATH`; where it is not there, `skein fleet init` and `skein fleet start` say so by name.
Each fleet's record is a DuckDB database in skein's state folder, and the machine has one of its own.
`skein-database` alone opens them, and writes each through one writer.

skein is four programs. Beside `skein` and the Engine, `skein-database` is one per user
too: it holds the databases, takes writes from the Engine alone, changes their layout when an
upgrade asks for it, and `skein engine stop` and `skein engine restart` end it. The Engine starts it, and starts it again where it
ends. What it had not confirmed is sent again, each write kept once. After three starts in a row the Engine
waits ten seconds before each further one, and its log says why.
An upgrade into another folder, or going back, leaves the `skein-database` before it running. The Engine
ends one of another release or from another folder than its own, and starts the one beside itself before it
writes. What it had to write waits for that. Where the old one can't be ended, the Engine's log says which process to end.
Claude Code's hooks run `skein-hook`, a small program that asks the Engine and ends. What the Engine doesn't
answer it hands to the `skein` beside it, and a session's start and its inbox run `skein` directly. The wait of an
idle agent is `skein-hook`'s too: it holds the one read, and starts `skein` only when something may have come. Each start of an agent writes which program the hooks run: with no `skein-hook` beside `skein`
they run `skein` for everything, as they do from the `.rpm`, which doesn't carry it. A session that was up before an
update keeps the hooks it started with.

**When the Engine isn't running.** A person's `skein fleet start`, `skein agent start`, `skein agent run`, `skein agent pause` or `skein agent send` hands its round
to the Engine, and starts the Engine where it does not answer: through its unit where one is
installed, else the `skein-engine` beside `skein`, which then runs on its own and is not kept
up at login. That command says so, with `Engine started (0.8 s)` once it answers, and `skein doctor` says it while it runs that
way; `skein engine enable` installs the unit. No start of a fleet or an agent installs or
removes a unit, or loads one that is not loaded; `skein engine restart`, a person's, loads the one this shell writes, and an agent's session is refused any load, unload or run again of
the Engine. A command refuses only where the Engine can't be brought up in its wait, or at once
where the program it started ends before it answers and no other Engine is coming up: it ends
not ready (exit 4), saying what failed and `skein engine start`, which
starts it. The wait is 30 s, and through a unit the unit's `restart_pause`, taken for no less than
its 60 s default, and 30 s more, for a unit that fails as it starts and is run again after that
pause. A start or a restart doesn't sit the pause out: on every system a unit with no process is
stopped and then started, and so is one that a restart finds running, since a manager can hold
back a start of a unit it was never told to stop. One that was loaded from another file, or that
doesn't start at login, is left to the manager's own start or restart, as a stop could leave
nothing to start, and there the pause can still hold it back. After a few seconds the command says what it waits for and until when. Past it,
while the service manager still holds the unit, it ends not ready with `engine_restarting`: the
Engine may come up yet, `skein engine status` says when it has, and nothing needs starting. On macOS a reload
that meets launchd while the old Engine is still going away (`launchctl bootstrap` exits 5 or 37)
is tried again after a wait, five times over about 15 seconds, and one that still fails says
whether launchd holds the Engine or nothing runs it. The unit's KeepAlive restarts an Engine
that was loaded and ended; one that was never loaded has nothing to restart it until your next
login or `skein engine start`. Command by command:

| Command | With the Engine not running |
|---|---|
| `skein fleet start`, `skein agent start`, `skein agent run`, `skein agent pause`, `skein agent send` | starts the Engine, then hands it the round; a dry run says it would start it |
| `skein data`, `skein data backup`, `skein data export`, `skein data restore` | need no Engine: `skein-database` keeps the databases, and a person's starts it where it isn't running and says so in one line on stderr, `Skein Database started to read the data (0.4 s)`, which `--json` leaves out for all but a backup and an export. Where it can't be started they exit 4. An agent's `skein data` starts nothing, says the data is unread and exits 4 |
| `skein fleet report`, `skein fleet usage`, `job history` | a person's starts the Engine, which answers for the past, and says so in one line on stderr, which `--json` leaves out: `Engine started to read usage (0.8 s)`. Where it can't be started, `skein fleet report` and `skein fleet usage` say why on stderr, print the rest with the Engine's part unread and exit 0; `job history` has nothing else to print and exits 4 |
| `skein agent stop` | starts no Engine: it asks for the stand-down itself, ends the session once the tree is clean and pushed, and says its lines are not recorded |
| `skein fleet stop` | as `skein agent stop`, for every agent; the fleet stays on the Engine's list, and it says to run it again once the Engine is up |
| `skein agent send --held` | refuses (exit 1): the agent's held notes are in the Engine's inbox, which can't be read |
| `skein fleet history --check` | starts no Engine: the history is unread, and it ends not ready (exit 4) |
| `skein agent` | starts no Engine: it reads Claude's list and records, and says the Engine is down and what is unread only while something needs it: an agent runs, is queued, fell or can't be read. One line says how it last stopped, where it has run here. An agent with no session reads exited or not started by its transcripts: a hold or a waiting start is in the Engine's databases alone |
| `skein fleet start -n`, `doctor` | start no Engine: they read Claude's list and records, and say the hook events are unread; `doctor` names the stopped Engine, and a person's `skein fleet start -n` says it would start it, with each agent's start checked once it answers |
| `skein engine start` | starts it; `--dry-run` shows what it would start |
| an agent's own command, `skein engine logs` | never starts it; an agent's `skein fleet report`, `skein fleet usage` or `job history` says the past is unread and ends not ready (exit 4); its `skein data backup`, `skein data export` and `skein data restore` are refused (exit 5) |
| a tool call in a session skein started | refused: `skein-hook: refused (engine_down).`, then that skein's Engine isn't running and how a person starts it; a prompt and a stop are never refused |

**When the Engine is up but slow.** A slow Engine is not a down one. "Up" is read from the
Engine's lock, which it holds for as long as it runs, never from how fast it answers. A tool
call's hook waits for the Engine's answer for a second, a closed guard's until half a second
before its own limit. If no
answer comes and the Engine is not down, the plain tool-call hook answers alone from local
files: the line-ends check, the check that a shell line can be read, the kill guard, the GUI
guard and the heavy-job slot still deny, and
the messages' rate and held guards let the call through, since they need the Engine's counts. The same holds when
the Engine answers that it speaks another release's door, as it does for a moment while a new
skein is installed, or that it doesn't answer hook questions at all, and when the call to it
fails some other way. Its record is kept as an unsent file, marked `answered_alone_ms` with how
long the Engine was waited for and `reason_code` with why, and the Engine takes it in once.

**When the Engine is restarting.** An Engine holds its lock from before it listens until after
its socket closes: starting, it opens its databases first; stopping, as an install's swap
stops it, it ends its loops and closes its databases last, which can take tens of seconds.
A tool call that finds the socket closed while the lock is held waits for the Engine to come
back, asking again every quarter second for up to 10 s from the call's start, and a call that
finds the Engine down asks once more after half a second, since a swap leaves a moment when
neither Engine holds the lock. A planned restart says so for as long as that moment lasts:
`skein engine restart`, a `skein fleet start` that starts the unit again and an install's swap the login unit
brings back leave a mark, `engine/restarting.json` in skein's state folder, and while it is
there a tool call waits as above though nothing holds the lock, and so does every `skein`
command that acts, the `skein engine` ones aside. The Engine that comes up takes the mark out. A restart that stopped the Engine and
brought none up says so in it, and nothing waits for that one, nor for one two minutes old; but while
the mark is there `skein engine`, `skein agent` and the app say that a restart stopped the Engine, not a
person, also where the restart itself was killed half way. An Engine stopped on purpose leaves none. An Engine that answers in that time answers the call. One that
doesn't refuses it with `engine_restarting`: "skein's Engine is restarting and didn't answer
in 10 s, so this tool call is refused and nothing ran. Nothing needs starting: try the call
again in a minute", so an agent asks a person only when the Engine is stopped. The plain
tool-call hook's limit is 12 s to hold that wait.

Only the hooks that need the Engine refuse instead, and they are one list in the code
(`needsTheEngine` in `internal/hook`): the closed guards, gate and ask, since a push or an
answer past them can't be taken back. They say "skein's Engine is running but didn't answer
in 40 s, so this tool call is refused and nothing ran. Nothing needs starting: try the call
again." The Engine gives a closed guard's answer once skein-database has confirmed the decision's
row. Without that word 5 s before the hook gives up, or once skein-database is given up on, it
gives none, the call is refused, and where the row says allow a deny is sent right behind it.
Where the lock can't be read, the refusal says so and to try again. A down Engine, a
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
| `engine_slow` | it is up and gave no answer in time | safe |
| `engine_failed` | the call to it failed, not for time; the refusal names the error | safe |
| `engine_unread` | no answer, and its lock couldn't be read | safe |
| `door_mismatch` | it and the hook are of two releases | no |
| `not_set_up` | the fleet has no database on this machine and was never set up here | no |
| `event_unread` | the tool call itself couldn't be read | no |

Each tool call refused that way also keeps one unsent `guard.decision` line: guard `engine`,
the deny, its token as `reason_code`, and the entry it came through. The Engine takes those
lines in once it answers, so refusals while it was down can be counted.

**Coming back.** The service manager starts the Engine again when it dies, and leaves it
stopped after a clean exit. An end that was asked for is a clean exit to it also where it fails,
or runs past its 40 s limit and is cut, so a stopped Engine stays stopped; `skein engine stop`
then says what it failed on or ended without, and ends skein-database after it. Where the exit itself does not return within a second, the process is
killed, and the service manager starts it again. `[engine]` in machine.toml changes that: `restart_pause` is the
one pause before each start again (`"60s"` unless set, at least `"5s"`), and `restart =
"off"` leaves a dead Engine stopped until the next login. `skein fleet init` writes both
into an installed unit. A fleet's loop that ends is run again by the Engine after
`worker_restart_gap` (`"10s"`), doubled for each other end in `worker_restart_window`
(`"30m"`); one that ended `worker_restart_max` (5) times in it is no longer kept, said once in the
Engine's log and by `skein agent`, until a person runs
`skein fleet start`, which counts its ends anew and leaves every other fleet's loop as
it is, or the Engine starts again. An agent's `skein fleet start` of such a fleet is refused.
`job_history_days` is how long the Engine keeps `skein job`'s runs, which `skein job history`
reads (90 unless set, at least 1). `http_hook` has tool calls
asked over http (below). Starting the Engine at boot with nobody logged in is yours to set up:
a login item on macOS, `loginctl enable-linger` on Linux.

**Tool calls over http.** Each tool call starts a small program that asks the Engine about it.
With `http_hook = 48417` (any free port from 1024) under `[engine]` in machine.toml, Claude
Code asks the Engine itself, on 127.0.0.1, and starts none. It is off unless set. To turn it on:
set the port, start the Engine again, run `skein fleet init`, and start each agent again.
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
least `"1m"`) writes every goroutine's stack to the Engine's log and ends that fleet's loop, which the
Engine runs again. The Engine asks its own door "are you up" every `door_every` (`"1m"`, at least
`"10s"`), and one that does not answer within `door_limit` (`"30s"`, at least `"5s"`) ends the
Engine the same way, stacks in its log, for its unit to start again. Each is an `[engine]` key in
machine.toml, a time in whole seconds. `safety_round` is another: how often a fleet's loop runs
a round that nothing it was told started (`[sweep] every`, `"1m"`, unless set; `"off"` for none).
`silence_read` is how long a working agent goes unheard before it is read (`"2m"` unless set; `"off"` for never), and `audit_read` how often what the events said is held against Claude's own list, to count any that never came (`"6h"` unless set; `"off"` for never). `skein agent` says when the fleet's loop last finished
a round.

A command the fleet's loop has in hand (a start, a stop, a pause) has a bound of its own, shorter than
the 15 minutes the Engine holds it: 14 minutes for one that may start an agent, 5 for any other, and
the command's own `--wait` on top, up to 14. Past it the command ends alone, stacks in the Engine's log, and is
answered as failed: what it did by then is named, and nothing more of it is applied. The fleet's next command is then
taken. An action that was under way is given 30 seconds more. One that has still not ended may still land, the answer says
so, and the fleet does nothing else until it ends.

**Slow work beside the round.** Work that walks a tree, the Engine's prune of the agents'
folders, runs beside a fleet's rounds in its loop, never in one: the round that finds it due
takes the machine's one prune (a lock in skein's state, so one fleet's loop prunes for all,
and a prune that dies lets it go with its process), starts it, and goes on. It runs one at a
time, under its own bound, `round_limit` again, which stops it and never ends the loop: it
deletes what it had judged by then (the last tenth of the bound is for that), keeps the weights it
walked, and ten minutes later a prune goes on from them, until one ends and writes its mark. A folder whose walk alone takes the whole bound is left out for a week, so the ones
after it have their turn. A running agent's folder is not walked. In a loop's first 30 minutes (or
`prune_every`, where that is shorter) a prune starts only when the disk is below its floor or a start or a job waits on it.
Each delete takes the fleet's turn. `skein agent` says a prune its fleet's loop runs, and
since when, and `--json` carries each piece's last run under `background`.

A clean stop's prune of its agent's old scratch runs there too, as `a stop's prune`: the close
hands it over and the round's end starts it, one agent after another, under the same bound. A
stop made while one runs is taken by the same run or by the next round's. The agent may start
again meanwhile, so what goes is only renamed in the fleet's turn, 50 entries at a time, once
its sessions are read again, and deleted after the turn is let go. An agent that was started
again, runs, or can't be read keeps the rest, and the Engine's log says so; the Engine's own prune
takes it later. Where the command you typed makes the close itself, the prune is the command's, as you wait.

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
all the Go runtime took from the system; DuckDB's memory, allocated in C, is in neither. It also says
what of the heap is idle (`heap_idle_bytes`), how much of that Go gave back to the system
(`heap_returned_bytes`, which the total still counts), the heap size the last collection set for the next
(`gc_goal_bytes`), and the highest the heap has been since the Engine started, as Go estimates it
(`heap_highest_bytes`). An Engine of an older release says none of the four: they are null, and `skein engine
status` prints `unread`.
`cost` is what the Engine process has spent since it started: its CPU time, what its heap was
given, its collector's CPU as the Go runtime estimates it, and its calls into C, DuckDB's among them.
`processes` is the Engine and each process it started, by footprint (the figure `footprint -p`
gives, which counts what the process holds) beside RSS (which also counts memory freed and not
taken back), and each fleet's loop, `role` `loop`, with the Engine's pid and no memory of its own, which is
in the Engine's figure. A loop has its last 20 `rounds`, each
measured from its start to its rows sent, with no timer of its own: when it ended and why it ran,
its wall time and CPU time, what its heap was given, its collector's CPU, each step's wall time
(`repairs`, `reading`, the roster read again among it, `turn`, `apply`, `feed`, `skein fleet report`, `rows`;
a step run twice in a round counts once with both times), and its asks of the Engine for the history and the lines they
handed back. The times and steps are the loop's own; the CPU, the allocations, the asks and the
processes started are the whole Engine's over the round, other fleets' and the tool calls' among them. A CPU time this build does not read is null, with why in
`unread`. `skein agent` reads its fleet's loop's rounds from here and says them in one line,
`loop 14 rounds in 10m0s, 6% of a core; a round 210 ms (reading 120, feed 40, apply 30), 2.0 MB
allocated; worst round 640 ms with 3100 ms cpu, p90 260 ms`: the rounds' CPU over the span from the
first one's start to now, and a round's mean wall time, its three longest steps and its bytes
allocated, then the worst round's wall time and CPU and the p90 of the wall times, the burst the
mean hides, with `cpu unread` where a round's CPU was; `--json` carries them under `cost`. With the Engine not running it says no cost.
The line ends
`cpu, bytes and processes are the whole Engine's` (`shared` in `--json`). A round that
failed keeps why in `failed`; it planned and applied nothing and wrote no `watch` line. While the
last rounds fail, status says so in a line of its own, `the fleet's rounds fail: the last 3, since
<time>: <the last reason>` (`failing` in `--json`); the loop says a reason once, and again only
when it changes, and from the third failed round in a row tells the roster's top agents once a
spell, closing no other notice. `routes` is the door's calls by route and by asker, the
command that made them (its words alone, never a flag or an argument), with the last minute's calls,
the total, and the mean and longest time; askers past 32 for a route count as `other`.

**The loops' Go memory.** Every fleet's loop shares the Engine's Go heap, and skein sets no limit on it.
`[engine]` `worker_memory`, `worker_gc` and `worker_profile` in machine.toml set what no fleet
has any more: each is read past with a warning that names its line, the rest of the file stands,
and the line can go. `GOMEMLIMIT` and `GOGC`
in the Engine's environment are the Go runtime's own, for the whole Engine.

**A fleet's keeping state.** The Engine's door answers `GET /engine/keeping` with each fleet on its
list: `kept` since the time its loop started, or `held` since the time it was held after N ends
(the Engine stops keeping a fleet whose loop ended `Most` times within its window, and no agent queued for that
fleet starts until a person runs `skein fleet start` or the Engine starts again), and when its last round
finished, left out where none is read. engine.log says a `held` fleet in the same words. A fleet the
Engine was never handed is not in the answer: the CLI lists those from `fleets.json`.

**One loop a fleet.** Every fleet has the same kind of loop, and one at a time. A fleet has
it from its first start on; one nothing started gets it with its first `skein agent send` or other command that acts, and keeps it until the Engine stops. The loop sleeps until the
Engine hands it a command, and the Engine tells it when the fleet is handed over: it makes rounds
only from then until its last agent is stopped or paused, which ends the loop, so a fleet nobody
handed over is never reconciled. The Engine tells that fleet's leads so once, after 3 minutes, while
their sessions run, and `skein agent` says it while an agent is up. Such a fleet's
commands each run from the roster and in the environment of the shell they were typed in; a fleet
handed over runs them in the environment it was handed over with. A loop is replaced only when its
fleet is handed over from another roster file or environment than the loop runs with.

**The Engine's background jobs.** The door answers `GET /engine/jobs` with one row for each
database's writer (the machine's, then each owned fleet's, named `writer skein`) and one for the
intake lane below it, which the history's intake and the sweep share: busy with what and since when
(left out while idle), the writes waiting and how long the oldest has waited, and how long its last
transaction took (left out before it has run one). A database that does not say what its writer does
is a row with `unread` and the reason, never idle. Each listed fleet also has a `measures` row
with `last_at`, when the world its rounds last kept was read, or `unread` where none is kept: it has
no queue, so no waiting count. `hook_p99_ms` is left out: the Engine holds no
hook timings yet, so the answer does not say 0.

**What `skein engine` prints.** With no command it reads the Engine's own run, its fleets
and its background jobs from its socket and prints the Engine's state in plain words: since when
it runs (hh:mm local), how long it took to answer, one line a fleet (its count line, `6 running
(2 need you) · 10 queued · 11 off · 1 down`, a part at zero left out, and where the Engine stopped
running its loop, when its queue stopped, after how many ends and the line that starts it again, or that it
starts again by itself once what its last loop began has ended), one line a background job (busy
with what since when, what waits for it and how long the oldest has waited, how long its last unit
took), how long each fleet's loop waits after its last round and how long that round took
(`round_gap_s` in `--json`), what waits for room, the hook's p99 (from the door's own table; `unread` only where it has answered no hook call yet), and one line
a database after the Engine's own Go memory (its memory, temporary files, file and log, then its four
largest memory tags). A part the
Engine did not answer says `unread`, never 0. `--json` gives `since`, `answer_ms`, `fleets`, `jobs`,
`hook_p99_ms`, `waiting`, `databases`, `go_memory`, `cost`, `processes` (a loop's with its last
`rounds`) and `routes`, null where unread. With the Engine not running it prints one line,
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
- what a fleet's loop would still do by itself, as its last round said: an agent that fell and is
  started again later. One `[sweep] restart_max` holds waits for a person, so it does not count;
- a command that waits for its answer, or an open view;
- work of its own: a backup, an export, a sweep, an event not stored yet, a `skein job`.

What it can't read counts as needing it: a session that names no process, or a fleet whose last
round failed. As it stops, a call that comes waits while it looks once more, so a start queued at
that moment keeps it up; a call it no longer takes finds it down, and an Engine started then waits
for the old one to close. An agent paused or stopped with nothing to come does not keep it up.

Each fleet's history gets a `rested` line, and the next command that needs the Engine starts it. A
tool call never does: one that comes after such a stop is refused with `engine_rested`. `skein
engine` says whether start at login is on. It and `skein agent` say how a running Engine was
started (at login or by hand) and what keeps it up or when it will stop, or how it last stopped.

The start after such a stop reads no fleet at once: nothing of any was alive, no start waited and no
timer was set. Each fleet is read at its first event, or at its safety round. It is read at once
where something moved while the Engine wasn't running (its config, a line of its history, a session), where
any of that can't be read, and after every other end of the Engine: a person's stop, a crash, or an
upgrade.

An Engine its login unit started never stops by itself, and with the unit installed every start
goes through it, a command's too, so with `skein engine enable` the
Engine stays up. Windows has no login unit, so there it always may stop.

**Start at login.** `skein engine disable` stops the Engine starting at login, and `skein
engine enable` turns it back on. Neither starts or stops it now. It is off until you turn it on, and `skein
fleet start` says which it is. On Linux `skein fleet init` leaves a disabled unit disabled, and starts it
when it needs the Engine, writing it again first where it differs.
On macOS disable removes the unit's file, so skein keeps your choice in its state folder until you
enable it again.

**The Engine's log.** The Engine started by its unit or by skein writes its log to
`engine/engine.log` in skein's state folder, a new file at local midnight, the old ones beside it
named for their day. `log_keep` under `[engine]` in machine.toml is how many files it keeps,
today's among them (7 unless set, at least 1, which `skein fleet check` holds). What the process prints
before its log takes over, or a crash's trace, goes to `engine/engine-panic.log`, which `skein
engine logs` names when it holds anything. A unit written before this logs to `engine.log` itself
until `skein fleet init` writes it again. Every line of the Engine's log, of a fleet's `watch.log` and
of its `watch.crash.log` starts with its time in UTC, `2026-12-11T23:28:15Z`, so a fault is dated
by the line and not by the file's mtime.

## Where skein keeps things

| What | Where |
|---|---|
| the machine's limits | `~/.config/skein/machine.toml` |
| skein's state folder | `~/.local/state/skein` (`$XDG_STATE_HOME/skein` where that is set) |
| the machine's database | `_machine/machine.duckdb` in the state folder; among its rows, one for each job queue and for each run that holds or waits for a slot, which the Engine writes as it changes, from the slots' own files: `skein job` reads those files itself, with an Engine or without. It also keeps a row for each account and each of its usage windows, with what was used and when it resets, under the account's label and never its email; an account it can't read keeps its last figures and says why |
| a fleet's database | `<fleet>/fleet.duckdb` in the state folder, one per fleet |
| an agent's scratch | `<fleet>/agents/<agent>/scratch` in the state folder |
| what the Engine measures again on each pass | `<fleet>/` in skein's cache folder, `~/.cache/skein` (`$XDG_CACHE_HOME/skein` where that is set): the agents' folders' weight, `agents-disk.json`, and the world a round read, `observed.json`, with what the history answered that round of each agent, which send, start and a `skein fleet start` the Engine applies plan from while it is a few seconds old and the history has moved no further, asking the Engine only for the lines past it; and how far its history is taken in, `intake.json`, which `status --json` carries; a file lost there reads as not measured until the next pass writes it again |
| an agent's worktree | `~/.local/share/skein/<fleet>/agents/<agent>`, unless the roster names another folder |
| the Engine's socket | in the run folder (`$XDG_RUNTIME_DIR`), else a temp folder of skein's own; its path is written in `engine/socket` in the state folder, where every command reads it |
| the Engine's log | `engine/engine.log` in the state folder, and `engine/engine-panic.log` for what it printed before its log took over or a crash |
| the Engine's profiles | `engine/profiles`, a folder for each `skein engine profile`, the newest five kept; no rule, prompt, message, config text or credential is in one |

## Root and credentials

skein never runs as root, and holds no credentials. It uses the git, gh and Claude logins
already on the machine and never prompts for one.
