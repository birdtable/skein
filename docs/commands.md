# Commands

`skein <command> --help` says what each one does, with examples. Run `skein` alone at a
terminal and it offers them. A command does what it says when you type it, and with `--dry-run`
says what it would do and changes nothing. A dry run ends done, exit 0, whatever its plan holds;
it fails only where the plan could not be made.

Five commands ask before they act, since what they take away does not come back by itself:
`skein data restore`, `skein prune`, `skein agent remove`, `skein fleet remove` and `skein engine stop
--with-agents`. No other command asks for a yes. `--yes` answers in advance; with no terminal and no
`--yes` they exit 2.

`--apply` is gone, for a person and an agent alike: a command that acts and is given it exits 2 with
`reason: renamed`, names `--dry-run`, and runs nothing. `skein fleet check` finds it in what the fleet's
agents read.

A command of one agent needs the agent's name. With none, or an empty one, it exits 2 on the reason
`no_name`, for a person and an agent alike, so a script whose `$NAME` came out empty never stops the fleet.
The whole fleet has commands of its own, `skein fleet start` and `skein fleet stop`.

## The fleet

| Command | What it does |
|---|---|
| `skein fleet` | what needs you in every fleet, the longest wait first, then each fleet skein knows: its agents counted and the roster it names; `skein fleet list` is the same |
| `skein fleet init [FOLDER]` | in a folder with no `skein.toml`, write a starter and its run log: `--name` for the fleet, `--repo` for the repo its agents work in (the folder's origin where it is left out, else `me/<name>`), `--agents 3` for a lead, a builder and an e2e agent. One that is there is never written over. In both, install skein's Claude Code plugin and register the fleet; `skein fleet start` does either where it is still missing, as on a second machine. Where `skein-engine` is not beside `skein`, as after `go install`, the roster is written and the exit is 0: it says where `skein-engine` goes, and the next `skein fleet start` registers the fleet |
| `skein fleet start -n` | the roster against what runs, and each guard's verdict |
| `skein fleet start` | start what the roster names and isn't running, a line for each agent as it lands; from then on the Engine starts what waits for room and what falls, until the last agent is stopped or paused. It brings back the agents `skein engine stop --pause-first` paused and leaves every other paused one. It says whether the Engine starts at login |
| `skein fleet stop` | stand every running agent down, leads last, and nothing starts them again; one with unsaved work is refused with what the stop check answered, stays up, and the Engine goes on looking after its fleet (exit 5, `unsaved_work`). The Engine runs on while another fleet needs it |
| `skein fleet show` | each agent and its state, with what it needs of you where it needs you, and the machine they run on |
| `skein fleet check` | check `skein.toml` and every file beside it, naming each key it sets that this version does not act on, and each line of a card, a skill or an allow or deny rule that types a name 0.6 retired, with today's: exit 1 for any |
| `skein fleet report` | the morning report, since you last looked at the fleet in the app (18:00 where you never did, and for `--check`): what needs you, failures, stalls, the night in numbers, tokens and wakes over every session of the window, from skein-engine's records |
| `skein fleet usage` | each agent's tokens over the day and the week against its ceiling, then the week's by the kind of action that spent them; a budget warns and never stops an agent |
| `skein fleet history --check` | check the fleet's history as skein-engine keeps it, each machine's chain on its own; exit 1 where one breaks, 4 where the Engine could not be read. It only reads ([the history's chain](ledger-chain.md)) |
| `skein fleet remove NAME` | take a fleet off the list of those skein knows; its files and state stay. It asks first, and is refused, exit 5, while any of its agents runs, naming them |

## Agents

| Command | What it does |
|---|---|
| `skein agent` | the reporting tree, each agent with its state and the one fact that matters of it: what it needs of you (`needs` and `needsYou` in `--json`), what holds its start, since when it is down, or its context. A tree taller than the terminal folds a team into one row that counts it. `--team T` shows one team, `--all-fleets` every fleet skein knows, and `--plain` one line an agent, a tab between its name, kind, lead, state and fact; `--unmanaged` lists the sessions skein did not start. Once GitHub says that this login's hourly calls are used up, skein asks it nothing before the reset GitHub names, and `skein agent` (`forgeLimit` in `--json`) and `skein doctor` say until when; `skein agent` says too how many run-log lines wait on this machine for that, and so does the app on a fleet's screen while one waits. A write skein-database refuses is not sent again; `skein agent` (`refused` in `--json`) and `skein doctor` name the newest for a day |
| `skein agent add NAME --kind KIND` | add an agent to the roster |
| `skein agent import SESSION --as NAME` | bring a Claude session skein did not start into the roster |
| `skein agent update NAME --lead AGENT` | change who an agent reports to, `--lead operator` for nobody but you; a lead that is under the agent already is refused, exit 2. Nothing restarts |
| `skein agent rename OLD NEW` | call an agent something else once it stands down, and no other session works in its folder or below it: its roster lines, files, state, session and worktree move; its branch stays. Its next brief gives the NOW line it left off at under the old name, until it writes one under the new |
| `skein agent remove NAME` | take an agent out of the roster once it stands down, refusing unsaved work and while another session works in its folder or below it, and archive what its launcher made for it; the files git ignores in a worktree it deletes are named first |
| `skein agent show NAME` | what an agent does now: its status, since when it is up, how full its context is and its account, each unread where it can't be read; its effective config, each value with its file and line; and the last 20 tool calls of its session. It exits 1 where its status is unread, with the rest shown |
| `skein agent diff NAME` | its config against the one it last started with, exit 0 whether or not it changed (`differs` in `--json`), and 4 when no start recorded one |
| `skein agent brief NAME` | the brief a start gives it, made now. `--size` is its whole start context instead, part by part, in tokens: skein's brief and skills, the plugins and skills Claude lists, its tool definitions and system prompt, and the keys that cut each |
| `skein agent start NAME` | start one agent; one that must wait is queued, exit 0, with the guard that holds it and a `skein agent pause` line for each idle agent whose room it could take; in a fleet the Engine doesn't look after yet, the others stay off until `skein fleet start`. `-n` says each guard's reading too, in the order a start asks them |
| `skein agent start A B C` | start several agents, a lead before the agents under it: one that must wait or is refused does not hold the others, and the last line counts them; the exit is the first one's that fell short, else 0. `-n` is one plan for them all |
| `skein agent start --team T` | start every agent of a team, its lead first |
| `skein agent run KIND [TASK]` | a throwaway agent of a kind, counted against the cap |
| `skein agent stop NAME` | stand an agent down once its work is pushed; refused over unsaved work, exit 5, it says what the check answered and the two ways on: pause it with its work as it is, or have it save |
| `skein agent stop A B C` | stand several agents down, each checked on its own |
| `skein agent stop --team T` | stand a team's running agents down, its lead last |
| `skein agent pause NAME` | close an idle agent now, keeping its worktree and conversation; `--wait 3m` gives it longer than its 20 s on a loaded machine, and a pause the Engine took and did not answer goes on in the Engine |
| `skein agent pause A B C` | pause several agents, each checked on its own |
| `skein agent pause --team T` | pause a team's running agents, its lead last |
| `skein agent send NAME TEXT` | a note to an agent, waking it if it sleeps. Once the note is in its inbox the last line says `the note is posted` and the exit code is 0, whatever comes of the wake: don't send it again. The send waits for no round of the fleet. An agent that runs takes the note through its hook, and the fleet's next round wakes one that sleeps; where the note can't be read yet the line says why and that it waits in the inbox, and reads `needs you` where a person has to act, as at Claude Code's account dialog. Where the Engine runs no loop for the fleet, the send wakes the agent itself. A send that posts nothing ends `refused` or `failed`. With no TEXT it is read from stdin, which has 10 s to end; `--body-file -` waits for as long as it takes |
| `skein agent send A B C TEXT` | the note to each of several agents: one that is refused does not hold the others, and the exit is the first one's that got no note, else 0 |
| `skein agent send --held NAME` | every note held for an agent (or several), oldest first, each with its id and the ones you can `--withdraw` marked, under `--dry-run`; without it, their delivery, waking it if it sleeps. An agent a stop closed stays stopped, and its line says what starts it |
| `skein agent send NAME --withdraw ID` | one held note taken back, or every one you may with `--withdraw all`, and nobody woken: a note's sender takes back its own, a lead any an agent sent to one under it, a person any. What a person sent stays held until a person takes it back. Each has its line in the history, saying who sent it and who took it back |
| `skein agent attach NAME` | go into an agent's session, through the launcher that holds it: tmux at your own terminal, once it has said which keys bring you back, and Superset in its window, once it has said which workspace and tab. With no terminal, with `--no-input` or `--dry-run`, in an agent's session, or for a session its launcher can't take you into, it prints the line to run and runs nothing |

Inside an agent's session, `skein agent start`, `stop` and `pause` act only on that agent and the
agents under it, and so do `skein fleet start` and `skein fleet stop`, which say so. A `skein fleet start`
there that first has the Engine look after the fleet leaves off everyone outside that tree who is down, by name.
A top agent and a person act on anyone. It is a guard against a mistake and no boundary: `SKEIN_AGENT` is the session's to set.

## Teams and kinds

| Command | What it does |
|---|---|
| `skein team` | each team, its lead, its share of the cap and its agents |
| `skein team show TEAM` | one team: its lead, its agents, and its share of the cap with how many of them that lets run at once |
| `skein team update TEAM` | for a new team, the agents on no team become it under a new lead. For one that is there, `--lead` names another of its agents to lead it, who then reports to whoever the old lead did, with the old lead and those under it reporting to the new one; `--share` sets its share. Each agent keeps its name, worktree, session and config; `--cap` sets the fleet's cap, which restarts each running agent on its session |
| `skein kind` | each kind an agent can be of, the fleet's own and skein's starters |
| `skein kind show KIND` | a kind's effective config, each value with its file and line |

## Jobs, logs and this machine

| Command | What it does |
|---|---|
| `skein job [NAME -- CMD]` | run a heavy command in one of the machine's job slots; bare, who holds and waits, each with its lead and roster, and a holder whose run has used no CPU time for its job's `stall_after` (30m) as stalled, which its lead is told; a run also waits while less memory is free than it needs and another run holds a slot, and ends when the process that started it is gone ([configuration.md](./configuration.md#a-jobs-memory-and-its-caller)); a job's `cores` key in machine.toml is the run's `SKEIN_CORES` and nothing more, and its `env` table sets the rest of the run's environment, `${SKEIN_CORES}` and the caller's `${NAME}` read in, so `GOMAXPROCS = "${SKEIN_CORES}"` keeps go to it (a job with no `cores` runs without `SKEIN_CORES`, its own choice; every session skein starts has `SKEIN_CORES=2` outside a job), and `skein fleet check` warns where slots x cores pass the machine's cores less 2; the run's temp folder is a folder of its own, `skj-<random>` in this account's own temp folder for skein (`<temp>/skein-<uid>`, `<temp>\skein` on Windows), under `/tmp` where the caller's temp folder is too long for a tool's socket to fit the system's limit on a socket's path; where that folder is refused, as on a disk mounted `nosuid`, the caller's temp folder is used and `skein job` says why, named to the run by `TMPDIR`, `TMP` and `TEMP` alike, and removed when the run ends; a command a job's `quick` names, and its `quick_except` does not, runs at once with no slot; one that `own` names takes its slot itself and is run bare (docs/configuration.md); a command a job's `[jobs.NAME.proves]` names for a tier proves it of the clean tree it runs on: a run that exits 0 and leaves the tree as it found it is kept as the proof, and a second run of the same command on that tree is not made (it says when and by whom it was proven, and exits 0) unless `--again`; the command's program runs itself, so a shell function or alias of the caller's does not, and `--shell`, or `shell = true` on the job, runs it through the caller's `$SHELL -i +m` with the caller's PATH, at the cost of the shell's start each run: the functions of its startup files apply and their aliases do not, so write an alias the command needs as a function; neither is offered on Windows, where a `SHELL` such as `bash.exe` is refused and the command goes in a script instead; on macOS and Linux the command, and what it starts, can signal only the processes of its own run, unless the job sets `signals_outside = true`; skein job refuses to run it where macOS can't hold it to that; on a Linux that gives no block, and on Windows, nothing holds it, and skein job says so in one line ([configuration.md](./configuration.md#a-jobs-signals)) |
| `skein job NAME --detach -- CMD` | the same run in a session of its own, for one that may outlast the call that starts it (Claude Code ends a Bash call at 600 s): it prints the run's id at once, and the run waits for its slot and holds it there. On Windows a shell whose job lets no program leave it is refused, with nothing started: so is one inside a `skein job` run, and an agent's session on a tmux server an older skein started, until that server is started again. On Windows a program of a detached run may also leave the run by asking to, as a session host does, and any program of the run can ask; a run without `--detach` lets none leave. What left runs on after the run ends, and `skein job stop` does not end it: you do, by its own stop, as `tmux kill-server` is for a session host. One that leaves while the program that started it still runs in the run is ended with the run, so start what is to stay from a program that then exits |
| `skein job wait ID` | how a detached run ended, with where its log is and the log's last 20 lines, exiting with the command's own status; `--timeout 9m` bounds the wait, and a run still going then exits busy (3); a run whose process is gone and kept no exit has no verdict and exits 1; `--json` gives `state` (`running`, `ended` or `lost`) beside `exit`. A run's exit and log are kept in `_machine/job-runs/ID` of skein's state folder for a week past its last word |
| `skein job history` | each job run on this machine: queued, started, ended, exit, and the load and memory pressure at each end, its CPU time and peak memory, and `load-suspect` on a run that timed out or was killed (exit 124 or 137) at a mean load above the cores (its agent and lead get one note for the agent's runs of the last 15 minutes: rerun alone before you diagnose); `--since 24h`, `--agent A`, `--json` |
| `skein warm` | this worktree's setup step (a repo's `[repos."owner/name".setup]`): whether it is due, by its last run and its inputs' hash, and its run under its job, recorded; `--again` runs it due or not |
| `skein log now TEXT` | an agent's NOW line, written as the last line of today's run log on its repo's default branch by the fleet's loop in the Engine; a person's run is refused. The loop holds the line on the machine and answers `held`, and every 5 minutes writes every line it holds, one commit a file, in the order they came. Lines GitHub fails on stay held for the next write. A fleet's run log asks GitHub at most 100 times an hour: a write that would pass that waits, and `log now` says from when it is written. On a fleet nobody handed to the Engine the loop holds none and writes each line at once: a write GitHub fails on in a way that passes (an empty answer, a 5xx, no answer in time) is tried again after pauses, four tries in all, and a line still not written is kept on the machine (`kept, not lost`) and the next `skein log now` writes it first. While the loop's writes fail, `log now` says the line is held and not written, since when and why, and after 10 minutes the lead of an agent whose line waits is told, once. A line no loop takes (the Engine down or refusing the fleet) is kept on the machine too: `log now` says `held, not written` and why, ends 0, and the fleet's next loop writes it. A line held 10 minutes is told once to the agent that wrote it, with why, while its session runs, and `skein agent` says it until it is written. A day's log past 1 MiB goes on in `<date>_02.md`, then `_03`, which skein reads as the newer one. `--body-file <file>` (`-` for stdin) takes the line from a file, so its words are not in the command a harness's deny rules read, and neither the command nor the loop says them back. A line holds at most 8 KiB, and one that looks like it holds a secret is refused, however it was given |
| `skein doctor` | what this machine gives skein, a line a topic, read-only, with a line for each of skein-engine, skein-database and skein-hook that is missing, and for each of the first two that runs from another release or outside its lock; past three it counts agents, and `--json` names each |
| `skein doctor --capacity PROFILE` | how many of the roster this machine, or a profile of machine.toml, has room for, and what binds first |
| `skein prune` | the agents' folders in skein's state that may go; an agent's stay while a session works in its folder or below it. It says why each kept folder stays and how much would be freed, then asks. A repository with commits no remote holds is kept however old, the plan counts them, and git is asked about one again only once its `.git` or a remote's branches change; `--yes` answers in advance, `--dry-run` lists and exits 0, and with no terminal and no `--yes` it exits 2. An agent is refused |
| `skein proven TREE` | whether the run logs hold a passing verdict for that git tree; the pre-push hook asks it. With `--hosted` it asks the forge for the tree's hosted proof instead, which a tag's push asks. With `--tier TIER` it asks this machine's job history for a green run that proves the tier on the tree (`[jobs.NAME.proves]`), which a repo's own hook can ask before its tier. It only reads |
| `skein ci wait OWNER/REPO RUN-ID...` | for an agent, in place of `gh run watch`, which skein refuses: how those CI runs ended, a line as each does. It asks GitHub every 3 minutes, one list for all the runs, and a list that has not changed costs nothing of the hourly calls every fleet shares. `--timeout`, 40m when unset, bounds the wait. It exits 0 when all are green; a run that ended not green, skipped and cancelled too, exits failed (1), even with others still running when time is up; runs still going then exit busy (3), with the line that goes on waiting; and a run that can't be read at all exits not ready (4). While GitHub refuses for its limit it asks nothing until the reset |
| `skein` | at a terminal, skein's terminal app, on the alternate screen until q, ctrl+c or a signal, the terminal left as it was found; off a terminal, or in an agent's session, the help alone, exit 0, or with a `--fleet` skein doesn't know that name refused, exit 2 |
| `skein version` | this build |
| `skein hook claude EVENT` | what Claude Code runs for each event of a session skein started. Never typed |

## The Engine

skein-engine is one per user. A start of a fleet or of an agent starts it where it is down, and
has it look after the fleet. `skein engine enable` makes it start at login too, off until
you turn it on: launchd on macOS, a systemd user unit on Linux. What each
command does while the Engine isn't running is in [How skein works](how-it-works.md#the-engine).

| Command | What it does |
|---|---|
| `skein engine start` | start a stopped Engine through the service manager, or, with no unit installed or no login service running for this account (a container, a bare login), the `skein-engine` beside `skein`, saying then that start at login is off and why; where skein can't tell whether one runs, as after `su`, it starts nothing and says what to do; an Engine that ends before it answers is said with its own last line and the log that holds it; wait for its socket to answer, up to 30 s, or through the service manager the unit's `restart_pause` and 30 s more (1 min 30 s unless `machine.toml` sets a longer pause), for a unit that fails as it starts, saying after a few seconds what it waits for and until when; after an upgrade it first brings the databases to the new layout, and moves the login item to the program in the app, as `skein engine restart` does; and say for each fleet it resumes how many agents run and how many are unread, naming only those that did not come back (`--json` names every agent); an agent is refused |
| `skein engine stop` | stop the Engine, after a plan that says for each fleet how many of its agents run (`--json` names them); it exits cleanly, so the service manager leaves it stopped until `skein engine start` or your next login; it is refused, exit 5, while any agent runs, naming them, in a fleet the Engine keeps or a fleet registered on this machine, one whose state is unread among them, and while a registered fleet's file is gone (`skein fleet remove` drops it); a fleet whose `skein.toml` can't be read is counted from the Engine's rows and the launchers' sessions, and is refused only where an agent runs there or that can't be told, naming `skein fleet check --fleet <name>`, where `--with-agents` stops the Engine and leaves its agents open; an agent started while the stop is under way is not counted, and is stopped with the Engine all the same; `--pause-first` first pauses each agent idle at its prompt, and one that can't be paused, a session its launcher doesn't hold among them, is named and stops nothing, and the next `skein fleet start` brings the paused ones back; `--with-agents` first stands every running agent down, after the word `stop` is typed, or with `--yes` where there is no terminal, and refuses where one runs outside its launcher; a stop whose fleet's loop is still ending says so; the Engine has 40 s for its whole end, and past it says in its log what it still waited for, leaves every goroutine's stack there and ends its process, which stays stopped like any other the service manager was asked to end, and the stop waits 45 s; an agent is refused; an Engine of another release is stopped too, where no launcher of its fleets holds an agent, and is refused with `--pause-first` or `--with-agents`, naming `skein engine restart`. Once the Engine has ended it ends skein-database too, the program that keeps the databases, and with no Engine running it ends that alone; one that does not end is named, exit 1; `--back-to <release>` then sets the databases back to an older release's layout, every row kept, and leaves running agents up unless you give another flag with it ("Going back to an older release", below). Before you remove skein's files, run `skein engine disable` and then this, so nothing starts at login and neither program runs |
| `skein engine restart` | stop the Engine and then skein-database, the program that keeps the databases, and start both again, the Engine through the service manager or, with no unit installed, as `skein engine start` does, and skein-database by the Engine, so a change to `[store]` in `machine.toml` takes effect and a write that hangs is ended; with no Engine running it ends skein-database and starts the Engine; where skein-database can't be ended it names its process, starts no Engine and exits 1; then say once for each fleet how many agents run, naming only those that ran before it and do not now (`--json` names every agent; `--dry-run` counts them as they are); agents are not stopped, and their tool calls and sends wait up to 10 s for it to answer; it ends an Engine of another release too, after an upgrade or going back, and says which it ended and which runs now; between the two it has the new `skein-database` bring each database on disk to its layout, a copy kept first ("Before an update changes a database", below), and where one can't be it starts no Engine, names the database and why, and exits 1; on a Mac whose login item still runs the link `skein-engine`, as after the update that brought `Skein.app`, it moves the item to the program in the app, named Skein Engine, and an item it can't move is said and runs the Engine as before; it removes the login item `dev.skein.view`, whose command is gone; where the old one has still not ended after the stop's wait it starts nothing and says so, exit 4, safe to try again: `skein engine` shows when it has ended, and `skein engine start` starts the new one |
| `skein engine logs` | the last 50 lines of the Engine's log, and with `-f` each new one until interrupted (`log` is its older name): asked of the Engine while it is up, read from its day files while it is down, and the panic file named when it holds anything; it starts nothing, and an agent is refused |
| `skein engine profile` | have the running Engine write what it spends its CPU on over 30 s, and what it allocated before and after, to files in a new folder under `engine/profiles` in its state folder, without a restart; prints the folder and the `go tool pprof` line that reads each; the newest five are kept. An agent may ask too. The Engine writes one at a time: a second ask meanwhile is refused, exit 5, naming the one being written and until when. The files hold function names, source lines, sizes, counts and times, and one path, the Engine's own program: no rule, prompt, message, config text or credential, and no fleet's folder; only your account can read them |
| `skein data` | each database on this machine, its size and how old its newest backup is; exit 1 where a part can't be read. It asks nothing and needs no Engine: a person's starts `skein-database` where it isn't running, and an agent's then says the data is unread and exits 4 |
| `skein data restore` | name the newest backup of the fleet's database, its age and how many lines of history were written since, then ask for the backup's name and put it in the database's place; `--backup` names another in the folder, `--from` the folder, and `--machine-db` the machine's own database. An agent is refused |
| `skein data export` | write every table of the fleet's database to Parquet; `--fleet` names the fleet, and `--to` the folder the export's own folder goes in. An agent is refused |
| `skein data backup` | copy each database on this machine, the machine's and each fleet's, into one file while agents run; `--dry-run` lists them. An agent is refused, but for `--dry-run` |

**Backing up.** The folder is `--to`, or `to` under `[backup]` in machine.toml; the newest
`keep` copies of each database stay (7 when unset). With `every = "24h"` there (a duration of
1m or more; `never` when unset) the Engine copies each database again once its newest copy is
that old. `skein doctor` says how old each database's newest copy is and which file it is, or
that no backup is set.

**Folders others can write.** A session takes its umask from the tmux server or the shell that hosts it, and
0002, common on Debian, would leave each file an agent makes writable by its group. So an agent's command starts through
`umask g-w,o-w`, which only takes rights away: a stricter umask stays. skein's own programs take those rights away as
they start, so a clone, a worktree or a folder skein makes itself is narrowed too. `skein doctor` names each worktree, main clone and state folder its
group or others can write, with one `chmod` line that mends them all. On macOS and Windows it reads each folder's
access list too, and names who a list lets write, with no command, since `chmod` leaves a list as it is.

**Folders to watch.** `skein doctor` names no tool's cache; `watch` under `[disk]` in machine.toml
lists the absolute paths of the folders that fill this machine's disk (a Go build cache, a
browser download folder), and doctor's disk lines size each one, "none at" where it is not
there and "not read" where it could not be walked, and say skein never cleans it. The app's
Disk row (`m`, then ↵) shows what `skein prune` would free and why each other folder stays, with
"Keep everything" selected and a delete per fleet that runs `skein prune --yes`, then these folders. `skein fleet check` refuses a path that is not absolute.

**What the agents' own folders hold.** Doctor's disk lines size each agent's scratch and tmp, and it warns
of one that holds more than `scratch_warn_bytes` or `scratch_warn_files` under `[guards]` in machine.toml
(2 GiB, or 200,000 files and folders, when unset). `skein fleet check` warns of a limit below 1, which is
read as unset, and of a lane under `[lanes]` in skein.toml that names an agent the roster lacks, names one
twice, or joins fewer than two.

**How fast the databases grow.** Every hour the Engine measures the machine's database and each
owned fleet's, its file with its write-ahead log, into a row a day in the machine's database.
`skein doctor` says each one's size and how much it grew a day over the last week, and warns of
one growing faster than `store_growth` under `[disk]` in machine.toml (`"1G"` a day when unset,
`"0"` turns the warning off; `skein fleet check` refuses a value that is not a size). The morning
report says them in one line: all of them together, their growth a day and the fastest. A size
that could not be read is said unread, never 0, and so is the growth of a database measured on
one day only.

**Which layout each database has.** `skein doctor` says each database's record version, the last
step that brought its tables to their layout, and how many tables and views it holds, all read
from the database while the Engine holds it open. The Engine closes a quiet fleet's database, and
doctor doesn't open it to look: it says that one is not open.

**Exporting.** `skein data export --fleet <fleet>` has `skein-database` write each table to a Parquet
file of its own, in a new folder under `exports` beside the database, with a manifest of the
rows and a sum of the files. It checks the folder against its sum before it answers. The
fleet's history then gets one `exported` line with the tables, the rows and the folder, or what failed.
`--to <folder>` puts it in that folder instead, named for the fleet and the time: `skein-database` writes
it beside the database, copies it there, checks the copy and removes the first.

**Restoring.** `skein data restore` asks for the backup's name, typed in full, before anything
moves. `--yes` answers in advance; where lines of history were written after the backup, or can't be
counted, it is refused unless `--backup` names that backup too. With no terminal and no `--yes` it
exits 2. `--dry-run` and `--json` give the plan alone.

A restore has `skein-database` put the newest backup in the fleet
database's place, keep the replaced one beside it, write one `gap` line in the restored history
naming the backup's time, and check the history's chain. An agent kept from starting in either of the two
databases, by a person's stop or by skein, is so in the restored one, and the `gap` line names
those of the replaced one; where that one can't be read the line says so, and an agent stopped
since the backup may start again. The backup's copies of approvals are left out, since one may be
spent by now, and the next line of the history says so. What the backup still had queued is set aside,
so it is no longer shown or counted as waiting: the `gap` line names each, `skein data restore` prints that line, and
a round queues again each start the fleet still needs. The notes that wait for an agent after a restore are those
that waited in the replaced database: one taken since the backup is not delivered again, and one sent since still is.
Where the replaced database can't be read, none of the backup's is delivered, and the `gap` line names each by its
id, who sent it, to whom and when, never its text. `skein data restore --machine-db` does the same
for the machine's own database, which holds no history and no holds, so there is no `gap` line and no
chain to check. Only a person applies a restore. It needs no Engine; one that runs reads everything again, and
a finished session's transcripts are read into the restored database again.

**Before an update changes a database.** A newer skein may add tables and columns to the databases an older one
wrote. Before the first such change it copies the whole database beside itself, as `<database>.before-step-<version>`,
the version being the one `skein doctor` names. With no room for the copy, nothing is changed and the database is not
opened. If a change fails, the copy goes back in place, so the older skein still opens it. Two copies of each
database stay: the one just made and the newest other. After an upgrade run `skein engine restart`: it makes these
changes while no Engine runs, and starts the new one only once they are made. Replace `skein`, `skein-engine` and
`skein-database` together, since the change is made by the `skein-database` beside `skein`; without that file the
Engine makes it as it starts.

**Going back to an older release.** An older skein refuses a database a newer one has changed. So before you put the
older programs back, run this with the newer ones still in place:

```bash
skein engine stop --back-to v0.7.1
```

It stops the Engine and sets each database back to that release's layout. Every row stays, those the newer release
wrote too: the older one doesn't read the tables and columns it has no name for. Then put the older programs in place,
take `skein-database` away where that release has none, as v0.7.0 and v0.7.1 have none, and run `skein engine start`.
On a Mac the same command moves the login item from the program in `Skein.app` to `skein-engine` beside it, where the
older release puts its own program; once that runs, `skein-app` can go.
When you update again, `skein engine restart` makes the changes again, as after any upgrade. Running agents stay up;
their tool calls are refused while the Engine is down. A release this skein knows no way back to is refused before anything stops,
naming those it knows. A database that can't be set back is named, exit 1, and the same command tries again.
`--dry-run` shows what it would do.

## Which roster a command reads

A command finds its roster from `--file`, `--fleet`, `SKEIN_FILE`, `SKEIN_FLEET`, the `skein.toml` in the current folder or the first in the
folders above it, or the one fleet skein knows, in that order. The look upward stops at your home folder and at the root of a drive, and a
command that took a `skein.toml` from above says which on stderr:

```bash
skein agent --fleet acme
SKEIN_FLEET=acme skein agent pause builder-2
```

Every session skein starts carries `SKEIN_FLEET`. An agent that names another fleet with it still counts as its own
fleet's agent. The name the variable had before 0.6 is refused where `SKEIN_FLEET` is not set.

The Engine keeps the list of fleets. While it can't be read, a command that `--fleet`
names a fleet for stops and says so, and so does one that `SKEIN_FLEET` names a fleet for, unless the
`skein.toml` in the current folder is that fleet's: it never runs on another's. `--file` needs no list.

## The flags every command takes

| Flag | What it does |
|---|---|
| `--file`, `--fleet` | which roster, above |
| `-n`, `--dry-run` | says what would happen, changes nothing and asks nothing. A read that starts the Engine where it isn't running, such as `skein fleet usage` or `skein fleet report`, starts nothing and ends not ready. What skein keeps for itself is still written: what it last read of the phase, the tickets and the clones, a clone's fetched refs, and the run's own record. `skein --dry-run` opens the app with nothing to act through: it shows each command and runs none, and makes no fleet. It is a usage error on a job's command and on `hook`, which have no dry run |
| `-q`, `--quiet` | leaves out the lines on the way. A run that did it all says its closing words alone, and one that fell short says every line. The `reason:` line and the exit code stay |
| `--plain` | prints at a terminal what a pipe gets: no color, no lines fitted to the terminal's width, no mark. With `--json` it is a usage error |
| `--no-color` | prints no color, in the terminal app too, as `NO_COLOR` does |
| `--no-input` | asks nothing, as with no terminal and in an agent's session. A command that would ask before it acts exits 2 and names `--yes`. A list never asks |
| `-y`, `--yes` | answers yes in advance, where a command asks before it acts. It changes nothing on one that does not ask, and the questions `skein fleet init` asks for its answers are still asked. With `--dry-run` it is a usage error |
| `--json` | one JSON object on stdout, and no question is asked ([exit-codes.md](./exit-codes.md) says the shapes). A command with no answer to give refuses it, exit 2: `hook`, `completion`, `help`, `skein log` on its own and `skein` on its own |
| `--debug` | says on stderr how long each read and call took; stdout is the same |
| `--version` | prints the build and runs nothing |
| `-h`, `--help` | the command's help |

## Where a slow command spent its time

`skein agent --debug`, or `SKEIN_STATUS_TRACE=1 skein agent` (or any command), prints one `trace <what> <elapsed>`
line on stderr for each program it started (git, claude, tmux, Superset, ssh, hatch, gh, a hook and the
rest), each Engine call, each start guard it asked (`guard <name> <agent>`) and each step of its plan
(`step ...`) or of `skein agent`'s own reading (`step status git`), and ends with
`trace command <name> <elapsed>`, the whole run: what the lines above leave of it is work no line times.
Unset, it prints nothing.

## Names 0.6 changed

Commands go noun first. An old name is an unknown command, exit 2, and runs nothing; where one of
today's does what it did, the answer names it (`Did you mean agent pause?`). An old flag is an
unknown flag. `skein fleet check` finds the old names in what
the fleet's agents read. A deny rule on an old name, `Bash(skein stop*)`, denies the names
it has now too, `skein agent stop` and `skein fleet stop`, and check says what to write in its
place. One on `Bash(skein up*)` also denies `skein fleet start -n`, which was `skein plan`. One that holds `--apply`, `Bash(skein agent stop * --apply*)`, denies the
line without it too, and so its preview: write the rule without it. An allow rule on an old name allows nothing new ([configuration.md](./configuration.md), "Permissions").

| Was | Now |
|---|---|
| `skein status`, `skein ps` | `skein agent`, or `skein fleet show` without the tree |
| `skein up`, `skein plan` | `skein fleet start`, `skein fleet start -n` |
| `skein up --watch`, `up --once` | `skein fleet start`, after which the Engine makes every round |
| `skein up --watch-binary` | nothing: a candidate binary never runs the rounds |
| `skein down`, `skein stop --all` | `skein fleet stop`, which does both: `down` stopped no agent, and this stands every one down |
| `skein start`, `stop`, `run`, `send`, `add`, `remove`, `rename` | the same after `skein agent` |
| `skein park`, `open`, `adopt` | `skein agent pause`, `attach`, `import` |
| `skein release` | `skein agent send --held` |
| `skein config show`, `config diff`, `hook floor` | `skein agent show`, `diff`, `brief --size`, and `skein kind show` of a kind |
| `skein init`, `setup`, `projects add` | `skein fleet init`; what `setup` did for a machine, `skein fleet start` does too where it is still missing |
| `skein projects`, `projects forget` | `skein fleet`, `skein fleet remove` |
| `skein check`, `report`, `usage` | the same after `skein fleet` |
| `skein verify` | `skein fleet history --check` |
| `skein team TEAM` | `skein team update TEAM` |
| `skein backup`, `restore`, `export` | the same after `skein data` |
| `skein export --name` | gone: an export names its own folder, and `--to` says where that goes |
| `skein plan --capacity` | `skein doctor --capacity` |
| `skein tui`, `skein view` | gone: `skein` alone opens the app |
| `--apply` | gone: the command acts without it, and `--dry-run` previews |
| `--project`, `SKEIN_PROJECT` | `--fleet`, `SKEIN_FLEET` |

## Exit codes

A script can tell a refusal from a blind spot by the exit code: 0 done, 1 failed, 2 usage,
3 busy, 4 not ready, 5 refused. [Exit codes](exit-codes.md) says what each one means.
