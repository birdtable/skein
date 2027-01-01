# Where things live

If you're looking for something, start here.

    cli/cmd/     what a person types: one file per command, each returning an exit code
    surfaces/    what a person sees: cli/root/, the command tree, the banner's rule and exit
                 codes through cobra; cli/ui/, skein's style layer; tui/; api/
    kernel/      the architecture design's L0: what every layer may name, importing nothing of skein's
                 outside it (below)
    adapters/    the architecture design's L1, one directory per thing skein reaches:
                 runtime/claude/, Claude Code's command lines and the one place
                 claude runs; runtime/claude/read/, Claude's session records; git/, the
                 one git write: a main clone, an agent's worktree, its ignored files
                 copied in (G-604, G-605); machine/, the OS reader: memory, swap,
                 pressure, cores and boot time; proc/, the process table, kernel/spec's
                 Processes slot: whether a pid runs, since when, its tree and footprint;
                 Alive, whether a pid is still the process that started when a record says
    app/         the architecture design's L4: observe/, the one gathering of
                 what runs, matched to a roster and derived by one Derive, which status, the
                 plan's world and the TUI each read through; lifecycle/, what a
                 start needs before it runs: its agent's folder, used, made or refused (G-605);
                 initfleet/, what skein fleet init writes for a new project, planned and checked
                 before it is written, and the one writer the command and the app's new
                 fleet share;
                 logins/, what a roster needs of the machine's logins, each as one finding
                 doctor prints and the plan blocks with, its readings handed in (G-603)
                 host/, the machine's own faults that take the controls down with them: a
                 failing user lookup and a launchd that does not answer;
                 startconfig/, the config each start records, kept by facts/configrecord as
                 bytes under its hash, and what changed since;
                 agentrows/, a fleet's loop's rows: the fleet's Orchestrator row until
                 the engine commits it as it is, then each agent's agent_state, what moved
                 sent whole and a running agent's sign of life once a minute, to the socket
                 through spec.EngineRows, keeping only what it last sent;
                 Shown sends what a screen shows of each agent (spec.AgentShown) the same
                 way: one message a round, of the agents that moved, and none where none did,
                 with an agent's unsaved work as its last turn's end, or a stop, read it, and
                 its pane as the round's launcher said it, which status reads in place of
                 asking the launcher;
                 hookask/, a hook's question to skein-engine, shared by skein's own hook and
                 the small hook program (cmd/skein-hook): who the session is, each entry's
                 budget, the ask through a restart, an unanswered ask handed to skein, and
                 the wait at a stop, which either program runs
    facts/       the architecture design's L2: the stores of what happened, each the one place its file
                 is read and written (below)
    app/rostertree/  machine.toml, skein.toml, kinds/ and agents/ read from disk, each file once,
                 for domain/roster to merge into one effective config
    domain/state/  the eleven states, derived from what the runtime read (the architecture design, L3)
    adapters/launcher/  tmux, Superset and Orca behind kernel/spec's Launcher, and a fake for the tests
    adapters/runtime/  each agent CLI behind kernel/spec's Runtime; claude/transcript/ reads its transcripts
    adapters/gitread/   a worktree's branch, dirty paths and unpushed commits, through git status
    adapters/dirs/   skein's folders, paths.Dirs, from go-files appdirs: XDG on Linux and macOS,
                 LOCALAPPDATA on Windows; cmd/skein reads them once
    machine/     where machine.toml is; reader.go forwards the
                 OS reader's names to adapters/machine
    adapters/account/  the account switcher's files (cswap), read only: usage, resets, the active
                 account, the threshold, never a credential; Match chooses a start's home and
                 account once, as a value (kernel/spec.Account), and imports no machine.toml
    facts/registry/  the projects on this machine (rows of the machine's database); which one a
                 command means is app/projectscope's
    database/store/ the Store port (kernel/spec.Store) on DuckDB, in one file or in memory, with
                 the download and autoload of extensions off; built with cgo alone, and
                 the only importer of database/sql. One
                 database per fleet, <state>/<fleet>/fleet.duckdb, and the machine's own,
                 <state>/_machine/machine.duckdb (kernel/paths), each opened with its live
                 tables: a fleet's those keyed by its name, the machine's machine_room
                 (what its agents hold and, written by the Engine alone as they change, who holds
                 and waits for each job slot), account_windows (each account's usage and reset per window,
                 written by the Engine alone as they change), sends and engine_runs.
                 Outside it the database is
                 opened with OpenWriter, its one writer: one goroutine that commits the writes
                 waiting at once in one transaction, a failed write failing alone. fleet.go
                 puts and reads a fleet's Orchestrator, queue and timers rows through it
    database/upkeep/ the care of the databases: a backup, a restore with its gap line in the
                 ledger, an export and the bytes each takes; and keeper.go's standing backup,
                 sweep of old rows, size limit, compaction and measures over the databases a
                 program holds; and order.go, a backup, the newest backup, a compaction, an
                 export, a restore or a check (every table read whole) as
                 skein-database is ordered one, each ledger line naming the program
                 that did it; Keeper.Keep runs the sweep, the backup and the
                 measures side by side for skein-database. It imports the store and the ledger's
                 lines and nothing of the Engine, whose one port (engine/host/process Upkeep) its Keeper fills
    kernel/tickets/ a ticket state read through a seam the binary fills in (B-631)
    kernel/forgelimit/ until when the login's calls of the forge are used up, kept in the state
                 folder: the forge asks nothing before it, status and doctor say it (B-732)
    kernel/layout/ the words for how a Superset workspace is laid out (clone, session), which
                 skein.toml's check and the launcher share (G-618)
    kernel/fact/ the facts a reader hands on, and the file they came from: a leaf (L0) the parser imports; the file's dev and ino come from its
                 caller, read through go-files' fileid
    kernel/agentmarks/ an agent's agent_state row as the fold of what the Engine is told of it,
                 worked out before the row is sent to the database
    kernel/commitstream/ the commits of each project's database as one stream: skein-database's own,
                 and the Engine's to its clients (spec.CommitStream)
    kernel/lines/ whole lines from an offset: a torn last line waits, one past the cap is
                 passed over and counted, for the ledger, the spool and the rounds
    view/read/   what fills app/query/shape for status, capacity and the TUI
    domain/guard/  R4's checks on a start, each behind one interface: the cap, the share, a
                 kind's max, the phase, the machine cap, memory and the account, each handed
                 what it decides on as a value (L3)
    domain/words/  how skein says what it found: a missing access as one finding text,
                 which doctor prints and the plan blocks a start with (G-603, L3)
    plan/        the reconcile: the roster against what runs, the queue, Apply, the rounds
    standdown/   the stand-down request and its delivery, and what R3 calls unsaved
    jobs/        the machine's heavy-job slots: a flock per slot, waiters in turn
    hook/        what Claude runs for each event: records it, briefs, and guards (the unattended-runs design)
    domain/brief/ the brief's text, from what the hook read, under Claude's cap
    domain/gate/  which commands a Bash line runs, read as a shell reads it
    domain/phase/  the phase file's rules, how old a kept one may be, and what each phase allows;
                 app/observe's Phase reads it, off the remote or from facts/phasecache
    talk/        whether a person has focused on an agent, from their /skein:focus in the spool (G-601, B-651)
    watch/       who waits on a person, who stalled, and telling their lead, and a person
                 where the roster's [notify] routes it, once, as the notice decision (domain/notice)
                 and the fleet's notice rows say; it reads no CI run, a read of the shared GitHub
                 budget (B-722)
    adapters/notify/  the push to a person: ntfy, behind one interface
    report/      the morning report, from what the rest read
    tooling/     what only tests use, outside the architecture design's layers:
      screens/     the README's pictures, drawn from what the tests print
      pageframe/   the agreed design page, a file a frame, and what holds each screen's golden to it
      repo/        tests over the repository itself: R7's guard (hatch names over r7names'
                   list, and .gitleaks.toml's rules), the changelog, the workflows and the release;
                   the layers are depguard's rows in .golangci.yml
      r7names/     R7's list for hatch names: the floor's digests and a real roster's names;
                   r7list/ writes it outside the tree
      register/    docs/register, one file per bug or gap: each row checked, and the table
                   task register prints; split/ turns a docs/register.md back into rows
      clitest/     builds the real binary once and runs it
      golive/      the one-way link check, run by hand, signed out
      ask/         a person at a terminal for a test: a go-console session's questions,
                   asked as plain lines, answered
      acceptance/  the commands through that binary: exit codes, streams, dry runs
      readtest/    the made-up machine view/read's tests read
      fixtures/    the made-up projects every config test reads: acme (its roster, kinds,
                   agents' files, md companions and machine.toml) and tidy

## cli

skein prints through go-console's session (`cli/cmd/console.go`): its look, its
questions, its progress and its banner, in skein's words (`Words`), colours (`Look`) and
mark (`brand.go`). surfaces/cli/ui holds the theme, words, error page, closing words, Die,
Warn and Needed. The root makes the session once a run and nothing else sets it; a test
package's TestMain makes its own. What is left of Rook's copy in `ui/` prints through the
same session.

## kernel

    paths/    skein's own folders, an agent's binding file and its scratch
    spec/     what crosses the layers: Tri, a Command to host, a Git to read a clone through
    clock/    time as a value: the machine's, or a test's Fake
    environ/  the environment and folder a fleet's work runs in, carried by its context, the
              process's own where it carries none
    step/     one round or Command bounded: a panic in any of its goroutines ends it alone, and
              one past its limit is left behind, unable to act or to hold a lock
    seam/     the one shape every extension point takes: a small ordered registry
    nearest/  the one "Did you mean": the known key closest to a typo in a config file
    folder/   a folder's entries, and whether one that has none is missing or could not be read
    redact/   gitleaks' rules, one home: what the reads hand on and the logs write
    logx/     skein's structured log: JSON lines, redacted, no message and no token
    names/    every command's name, in one place: a rename is one line there
    retired/  the one table of the names 0.6 retires, each beside what replaces it: the
              refusals, the help's renamed block and fleet check read it
    workspace/ the folder a start asks for: its clone, folder, branch and where the
              branch comes from, which a launcher or the git adapter makes (G-605)
    access/   one reading of an access a roster needs, as an adapter read it (G-603)

## facts

    ledger/   every action taken or refused with its reason, kept by skein-engine
    event/    an event's shape, its kinds and its sending to skein-engine, which keeps it
    inbox/    notes skein delivers to an agent without typing, kept by skein-engine in the
              fleet's inbox table; on disk only the agent's wake file, which its hook watches
    refused/  the writes skein-database refused, the newest, so that doctor and status name them
    runlog/   the run logs on the default branch: NOW lines and E2E verdicts, read through
              a spec.Git, so it parses and never runs git; Append writes a NOW line through
              spec.Forge's RunLog and PutRunLog, read again and retried on a moved file
    derived/  what a pass measures of a fleet and measures again (the agents' folders'
              weight, the world a round read, the intake's progress), as files of skein's
              cache folder, never the state folder: one lost reads as not measured (R5);
              its Port is the build's spec.Measures, the Orchestrator's way to it
    starterfile/  a new project's first files: whether a skein.toml is there, and the one
              made only where none is (app/initfleet's plan touches no file itself)

## The rest

    domain/roster/  build.go (the roster of a Doc), roster.go (the file's shape and Validate), starter.go (what init writes),
                 machine.go and machine_*.go (machine.toml's tables; BuildMachine makes them of a Doc),
                 keys.go (the settings' table), tree.go (config's files as one tree, each key checked),
                 resolve.go (the merge), effective.go (its result and hash), diff.go, warnings.go (check's warnings)
    app/rostertree/  load.go (every file, read once), kept.go (a tree kept while its files stand),
                 roster_load.go and roster_parse.go (skein.toml alone), machine.go (machine.toml)
    domain/state/  binding.go (which session an agent is, and which home and account it runs on,
                 written by the SessionStart hook under $XDG_STATE_HOME/skein), holders.go (the live processes of a
                 session, by the spec.Liveness it is handed), state.go (the state table),
                 ladder.go (Resolve, the ladder climbed); contract/ holds the State, the
                 eleven, the ladder's rungs and the Source what imports it takes
    kernel/spec/  launcher.go and runtime.go: the interfaces, the versioned handle, the Runner and the
                 start spec; the Mux is app/lifecycle's
    adapters/runtime/claude/   runtime #1: the flags, the
                 resume; exec.go, the one place claude runs, and only to read; agents.go,
                 claude agents --json read tolerantly; sessions.go, every config home's
                 list merged; open.go, claude attach; settings.go, the
                 built-in settings doctor reports; compat.go, the versions read;
                 conversation.go, whether a session has a transcript to resume
    adapters/launcher/tmux/   the tmux launcher: tmux.go, tmuxexec.go (the one place tmux
                 runs), run.go (its own run), job.go (a heavy job's command, the job host);
                 cmd/internal/wire registers both
    adapters/launcher/superset/   the Superset launcher: superset.go (a workspace per agent, by
                 tag, name and record), superset_move.go, superset_orphans.go, layout.go (the
                 clone and session layouts), titles.go, supersetexec.go (the one place superset
                 runs) and run.go (its run); cmd/internal/wire registers it
    adapters/launcher/orca/   the Orca launcher: orca.go (a terminal per agent), startfile.go (what a
                              session runs as, in a file that removes itself), record.go (which
                              terminals are skein's), exec.go (the one place orca runs)
    adapters/launcher/fake/   the launcher held in memory that the tests above the launchers hand
                 in: fake.New, Hold, Exit, ServerGone, Provide, Gone
    adapters/launcher/claudebg/   the claude launcher, claude --bg: argv only, refused (G-050),
                 on kernel/spec's launcher types
    adapters/signalblock/  spec.SignalBlock: the step that keeps a job's command from signalling a
                 process outside the job; cmd/skein hands it go-proc's sandbox, on macOS and Linux
    adapters/service/   spec.Service: the Engine as a login service through
                 go-proc/service, its one importer, which runs launchctl or systemctl through
                 Exec, the one runner; and the units skein writes, the plist on macOS and the
                 systemd user unit on Linux (G-220); cmd/internal/wire wires it in
    adapters/daylog/   a day log through timberjack, its one importer: a new file at midnight and a
                 count of days kept. skein-engine writes both: its own streams, through
                 StreamsKeeping, and each fleet's log, its loop's lines, seven days kept
    adapters/filenotice/   the system's notice that a file or a folder's entries moved, through
                 fsnotify, its one importer; skein-engine waits on it for an unsent event and for
                 its own program replaced, and looks on its own once a minute too
    adapters/databaseclient/   what the Engine asks of skein-database, one method a message
                 (spec.DatabaseMessage), over a send it is handed; nothing calls it yet. Program
                 is the program itself (cmd/skein-database): its health, an open, the Engine's word on the settings, and Starter.Up,
                 which starts it where none runs, never for an agent, waits where one ends, and
                 ends one that hangs through adapters/proc's EndDatabase. Program.EachMove hands
                 one function every move its stream tells of, and to read all again at each opening
    database/queries/  each shared question of those databases, by name, with what its answer
                       covers; reads alone
    database/answer/   the database's side of those messages: it calls the method one names
    adapters/engineclient/   spec.EngineDoor, spec.EngineRows and spec.EngineReads: a client of
                 skein-engine's socket, one request a call (Up, Own, LetGo, Await, the wait
                 after a start, PutOrchestrator, PutAgentState, SeeAgent and AgentStates), each
                 carrying the contract version, at the socket skein-engine recorded in the state
                 folder (engine/socket, this account's own, read through go-files' trust),
                 dialed through its LocalDialer port (dial.go): no record, or a socket nothing
                 listens on, is spec.ErrEngineDown, a permission refused or the context's end is
                 not. cmd/internal/wire wires it in, through edges' WrapEngineDoor, WrapEngineRows and
                 WrapEngineReads, as cmd.EngineDoor, which a person's up, start and stop --all
                 ask, cmd.EngineRows, which a fleet's loop sends its rows through, and
                 cmd.EngineReads, which status reads a fleet's rows through, and, through
                 WrapNotices, cmd.EngineNotices, the spec.Notices a round tells once
                 through (AddNotice, PutNotice, OpenNotices), the memory of who was told. Follow is
                 spec.EngineStream's: the engine's commits as JSON lines from a cursor, the
                 stream held open for as long as its context (stream.go). HoldNote,
                 HeldNotes, HandNotes and DropNotes are spec.InboxRows': a fleet's inbox,
                 the notes its Host holds for an agent until its session takes them (inbox.go)
    adapters/forge/github/ spec.Forge over gh, read only but for the run log's day file (runlog.go,
                 fenced to the runs folder before gh runs): a ticket's state (open or closed, its milestone), a repo's default branch, its
                 open pull requests and the CI runs on each head, held
                 notes' expiry (B-631); surfaces reach it through kernel/tickets's Tickets
    adapters/runtime/claude/read/   Claude's session records, ~/.claude/sessions/<pid>.json,
                 read into the kernel's spec.SessionRead: every runtime/claude list
                 takes its records from here, and a Records source is the folder alone
    adapters/runtime/claude/transcript/   Claude's transcripts, read streaming and from where a
                 file stopped: turns, tokens, steps, messages, MCP, background work;
                 facts.go, the facts it emits;
                 where.go, the one place a transcript's path is made
    database/process/   skein-database's life: the user's one database lock, its socket through
                 go-socket's listen, an open of each database once for all who ask, a broken one
                 named with its reason, no database closed under an order of upkeep, a
                 restore that waits for whoever uses its database, the writes last, so
                 none waits behind a long question, closes it, and opens
                 the restored one, told on the stream as replaced (replace.go), the
                 upkeep on its schedule over the databases whose settings the connected
                 Engine said are right (spec.DatabaseSettled, keep.go), and its
                 end once its rest has passed with no connection
    engine/host/   skein-engine's (cmd/skein-engine): door/, its socket, engine.sock in
                 the engine/ folder of skein's sockets folder (adapters/dirs' Sockets: the run
                 folder, else the Engine's own temp folder for skein, short enough for a
                 socket's path), private (0700, the socket 0600), or a named pipe of this
                 account's where go-socket gives one for that folder (its listen.IsPipe,
                 docs/wsl.md), through go-socket's listen,
                 another account's connection closed before a byte is read, through its peer,
                 and its path recorded in the state folder's engine/socket (Record), since
                 only the Engine chooses the folder;
                 routes.go its calls, JSON in kernel/spec's Engine* shapes,
                 each carrying the contract version: GET /up, GET /fleets, POST /own and
                 POST /let-go, the fleets kept by a Keeper; process/, its life: take the
                 user's one engine lock (lock.go, go-files' lock), open the
                 machine's database and the door, say where it listens, answer until stopped,
                 close every database, and Fleets, the Keeper, a fleet owned with its
                 database open (Databases, which the program hands in from database/store) and
                 a loop of its own in this process (worker/'s Run), kept in the machine's database's
                 engine_fleets, which a new process owns again before it listens
    view/read/   fills every shape from the readers above, over tooling/readtest's
                 made-up machine in its tests

A runtime builds the command line, and a launcher hosts it: no launcher knows a model, an
effort or a prompt. Every launcher hands its commands to a Runner: tmux's is
`tmux.Exec` (adapters/launcher/tmux/tmuxexec.go), which under `go test` runs only the fake in
skein's tmux stand-in (tooling/standin), and every other launcher's refuses (G-001). The tests hand
it one that records, or the fake.
