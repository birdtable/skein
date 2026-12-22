# Extending skein

skein has no plugin system, and doesn't want one: a seam, not a
framework. It has five places where a second implementation slots in beside the first,
each an interface with a fake, held in a small ordered registry (`internal/kernel/seam`). You add
one by writing the type, adding it by name in the code that wires a command, and copying the
tests the first one has. Nothing registers itself from an `init` function, and nothing is
loaded at run time.

Every extension keeps three rules:

- **One door to each program.** Only `internal/adapters/launcher/tmux`, `internal/adapters/launcher/superset`, `internal/adapters/launcher/claudebg`, `internal/adapters/runtime/claude`, `internal/adapters/proc`, `internal/adapters/gitread`
  and `internal/tooling/clitest` may import `os/exec`. A launcher that runs a program lives in an adapter of its own under
  `internal/adapters/launcher`; anything that reads `claude` lives under `internal/adapters/runtime/claude`, and only its
  `exec.go` runs it, while the starts and stops of `claude --bg` are the claude launcher's, through its own `exec.go`. `internal/tooling/repo`'s test fails otherwise.
- **Unread is not zero.** What could not be read is unread, with why, never a zero and never left out.
- **Claude first.** If Claude Code already does it, call it. Build only what it doesn't do.

| to add | the interface | where the first one is | the registry | its fake |
|---|---|---|---|---|
| a launcher | `spec.Launcher` | `internal/adapters/launcher/tmux/tmux.go` | `spec.Wired`, through `spec.Launchers.Add` | `fake.Launcher` (`internal/adapters/launcher/fake`) |
| a status source | `contract.Source` (`internal/domain/state/contract`) | `internal/adapters/runtime/claude` (`Claude.Sessions`, the list then the records) | `contract.Sources` | `contract.FakeSource` |
| an account reader | `account.Source` | `account.Cswap` | `account.Sources(dir)` | `account.Fake` |
| an opener | a launcher's `Open(handle)` (`spec.Opener`); the runtime's own, `spec.TargetOpener` | `tmux.Launcher.Open`; `claude.Attach` | the launcher's own; `claude.Openers()`, asked after the launcher by `spec.First` | a `TargetOpener` or `Opener` a test writes |
| a guard | `contract.Guard` | `guard.Account` | `guard.Registry` | `guard.Fake` |
| a file the hook delivers through | `hook.Watcher` | `hook.Inbox` | `hook.Deps.Watchers` | a `Watcher` a test writes |
| a notification channel | `spec.Notifier` | `ntfy.Ntfy` (`internal/adapters/notify/ntfy`) | `notify.FromMachine(url)` in `internal/adapters/notify`, wired into `spec.Channel` by `cmd/skein` | `fake.Fake` (`internal/adapters/notify/fake`) |
| a phase source | `phase.Source` | `phase.Git` | `phase.SourceOf` | `phase.Fake` |
| a run log source | `runlog.Source` | `runlog.Git`, over a `spec.Git` (`gitread.DefaultBranch`) | `runlog.SourceWith(git)` | `runlog.Fake` |

## A launcher

A launcher hosts a process and knows nothing of what runs in it: the command line is a
runtime's. It returns a `Handle` the next call reads back, says what it can do in
`Capabilities()`, and closes only what the caller has already stood down.
A launcher another owner writes keeps the contract [docs/launchers.md](launchers.md) states, method
by method, and runs its suite.

1. Write the type in `internal/adapters/launcher/<name>/`, on kernel/spec's types, with a
   `Run spec.Runner` field. Every command goes through `Run`: `spec.Wired.Runner(name)` gives
   tmux `tmux.Exec`, which runs tmux only and under `go test` only the fake `SKEIN_TMUX` names,
   and every launcher registered without one `spec.Refuse`, so a test sees the argv and
   nothing starts. A Runner takes an argv and nothing else, so a launcher whose program must
   run in the agent's folder with the agent's environment, and has no flag for either, leads
   its argv with env words (`env -C <dir> NAME=value ... claude --bg ...`), which its own
   Runner reads into the child's folder and environment: `claudebg.Exec` does, and runs no
   program called `env`, which Windows does not have.
   A launcher whose host keeps no label keeps its own record of each session it starts, under
   `LauncherOptions.Records`, and lists by that, never by a name: Superset's workspaces and
   the claude launcher's sessions are both kept so.
   A launcher that can list every project's sessions implements `spec.AllLister`, which
   the machine cap counts. One that leaves something behind for an agent, as
   Superset's workspace is, implements `spec.Orphaner`: `Orphans` names what it made for
   agents the roster no longer declares, by its own record and never by a label alone, and
   `ArchiveOrphan` clears one after reading it again, refusing with `spec.ErrKept` what
   is in use or not skein's. `setup`, `remove` and `doctor` call it. One whose
   workspaces have layouts implements `spec.Mover`, whose `Moves` names each agent that
   stands in another layout than its config's and whose `Move` takes an idle one out of the
   old, and `spec.LayoutReporter`, which `doctor` prints with each layout's cost.
2. Register it: tmux and Superset register into the `spec.Launchers` they are given
   (`tmux.Register`), and a launcher that hosts only one runtime's command line, as
   `internal/adapters/launcher/claudebg` does, registers itself into the registry it is
   given (`claudebg.Register`). Its `cmd/skein/wire_<name>.go` registers it into a
   `spec.Launchers` of its own and hands that to `wireLaunchers`, which puts it in
   `spec.Wired` wrapped by `edges.WrapLauncher`, so every call it makes is recorded
   (`TestEveryAdapterIsWrapped`). The wrapper carries only `spec.Launcher`'s methods: a
   caller asks for a role (`spec.Mover` and the others) with `spec.RoleOf`, which looks
   through `Unwrap`, never with `l.(spec.Mover)`, which a wrapper answers no.
3. Add its name to `formation.Launchers`, so `check` accepts it.
4. Copy the tests: `internal/adapters/launcher/tmux`'s (golden argv for a start, a close and
   a list; a handle another launcher wrote is refused; a list keeps only labelled sessions),
   a row in `internal/adapters/launcher/launchertest/launchers_test.go` (each launcher does
   what its caps say)
   and `internal/adapters/launcher/claudebg`'s: `contract_test.go` (the whole contract suite
   on the program's stand-in, with no row skipped), `exec_test.go` (the Runner runs its one
   program and nothing else) and `claudebg_test.go` (the start's argv as one line; the source
   scan that no code path spells `rm`).

## A status source

A source is a session list: each session's pid, folder, status and the home it was read
in. Claude's is the list (`claude agents --json`) with the record files filling the two keys
the list lacks, across every config home, merged by session id (`claude.List`).

1. Implement `contract.Source` (`internal/domain/state/contract`): `Name()` and
   `Sessions(ctx) ([]spec.SessionRead, error)`. A session that could not be read is a
   `SessionRead` with `Err` set and is kept. `Source` says where each came from (`spec.SourceList`, `spec.SourceRecord`).
2. A source that runs a program goes through one runner with a time limit, a cap on what it
   reads back and an allow-list of the calls that only read (`internal/adapters/runtime/claude/exec.go`).
3. A new key or a new value maps in `state.Derive`; an unknown value derives to unknown,
   never idle.
4. Copy the tests: `agents_test.go` (the version matrix in `testdata/compat`, and the fuzz
   target), `sessions_test.go` (several homes, a home that will not read, the records as
   the fallback, a reused pid, many callers sharing one call) and `exec_test.go` (every way
   the program can fail, through the fake in `testdata/fake/claude`).

## An account reader

A reader is a report: each account's usage and resets, which is active, and the threshold.
It never runs the switcher, never writes its files and never opens a credential.

1. Implement `account.Source` (`Name()`, `Read(ctx) (Report, error)`). A machine without
   the switcher is `account.ErrNoSwitcher`, which the guard reads as "nothing to read".
2. Name every account by `Account.Label()`, never its email: the label is what leaves the
   machine.
3. Add it to `account.Sources`.
4. Copy the tests: `accounts_test.go` (a slot reused by another account is unread; nothing
   under the folder is written), `homes_test.go` (the homes in their order, a swap mid-run)
   and `fuzz_test.go`.

## An opener

An opener says how a person opens a session where they can talk to it. It returns a
`spec.Command` (`internal/kernel/spec`), built as argv, and runs nothing: `skein open`
prints it.

1. Implement `spec.Opener` (`Name()`, `Open(Target) (spec.Command, bool)`). Return false for a
   session it does not hold. A Claude opener runs in the session's own config home
   (`Target.ConfigDir`, passed as `CLAUDE_CONFIG_DIR`), or it finds nothing.
2. Add it to `claude.Openers()` at its place in the order: Superset's deep link, `claude
   attach`, the tmux attach line, Remote Control's link.
3. Copy the tests: `internal/adapters/runtime/claude/open_test.go` (each target picks its opener, and
   one no opener holds opens nothing) and `TestOpenPrintsTheLineAndRunsNothing` in
   `internal/cli/cmd`.

## A guard

A guard is one of the checks on a start. It reads and never acts, and says how it fails: a reading it could not take refuses with `Unread` (failed, exit 1), a refusal on purpose has
`Until` where it lifts on its own (refused, exit 5), and a guard a person turned off passes with
`Off`.

1. Implement `contract.Guard` (`Name()`, `Check(ctx, contract.Start) contract.Verdict`, from `internal/domain/guard/contract`, which imports only the kernel) in `internal/domain/guard`.
2. Take everything it reads through an interface with a fake (the account guard takes an
   `account.Source` and a clock), so the test drives every branch.
3. Add it to the registry the planner asks (`fleet.guards` in `internal/cli/cmd/fleet.go`),
   in `guard.Order`: the cap, the share, a kind's max, the phase, the
   machine cap, memory, the disk, the account. A guard that counts what runs reads the
   `contract.Fleet` in `contract.Start`, which the planner fills and adds each admitted start to; one
   whose refusal means the machine is full belongs in `guard.Room`, so the queue's head
   holds what is behind it.
4. Copy the tests: `internal/domain/guard/guard_test.go` (queued until the reset by a fake
   clock, every unread reading refuses and names itself, turned off passes) and
   `fleet_test.go` (each guard's refusal, its pass just below the limit, its unread).

## The hook

`skein hook claude <event> [guard]` is `internal/hook.Run`, with everything it reads beyond
its payload in `hook.Deps`, so a test hands in a fake for each: the project's config tree
(`Load`), the phase and the run logs, what a push carries, the clock, the event send and the
binding writers, and the watchers. `hook.Machine()` is the binary's.

- **A recording event** maps to an event kind in `kindOf` and its data in `dataOf`. It never
  prints and always exits 0.
- **A closed guard** is a word after `PreToolUse`, an entry in `hook.Closed` with the tool
  it matches, and a function returning a `verdict`. `HooksJSON` gives it `onFailure:
  "block"`, and `TestThePluginsHooksFile` holds that nothing else gets it. Anything it
  can't read denies. The recording `PreToolUse` entry's matcher leaves out the tools a closed
  guard matches, so a call of one runs that guard's entry alone: the entry records the step
  and asks the open guards first (`toolBefore`), and each tool call starts one hook process,
  as perf's `calls_pre` holds.
- **An open guard** lives in the recording `PreToolUse` entry, as the rate guard does, and
  records `guard.unread` when it can't read.
- **A watcher** (`hook.Watcher`) is a file the brief names in `watchPaths` and
  `FileChanged` delivers through: `Path` is the file, `Wake` is what to tell the session,
  printed on stderr with exit 2. Claude's `watchPaths` "replaces the current dynamic watch
  list", so every watcher is in the one list the brief returns. The stand-down request
  is the second, `hook.StandDown`; a busy session's `Stop` is blocked once per request
  (`stopBlock`).
- **The plugin** is `hook.Files(skein)` and `hook.WritePlugin(dir, skein)`, which `setup
  --apply`, `up --apply` and `start --apply` show and then write; it carries the standdown
  skill. `skein` is the binary's absolute path.
- **The heavy-job slot** answers in the recording `PreToolUse` entry for `Bash`, through
  `Deps.Jobs` (`hook.MachineJobs`): a deny naming `skein job <name> -- <command>`, failing
  open. It reads a shell's `-c` script, heredoc and here-string as the commands it runs, and
  holds a shell whose script it can't see (one reading a pipe or a file), which may run
  anything.

What a launch gives the hook: the per-agent settings file carries
`crossSessionInbound` from `config.Effective.Inbound`, and `SKEIN_CONFIG` from
`Effective.Hash` in its `env`, with `SKEIN_PROJECT`, `SKEIN_AGENT`, `SKEIN_START_ID`,
`SKEIN_KIND` and `SKEIN_CACHE_DIR` (the agent's tools' caches folder); every start calls `config.Record(e)` first, and registers the project, which
the hook loads it through.

## The phase, the run logs and the watch

- `phase.Read(ctx, f, src, phase.Options{...})` is the one reader of the phase: the
  gate, the ask guard, the brief and the phase check at a start. A guard
  passes `Fetch: true` and never `TakeStale`; the brief passes both. `Reading.Known`,
  `RepoAllowed`, `MayAsk` and `Unattended` are what a caller asks.
- `runlog.Now` is an agent's `NOW` line and `runlog.Verdicts` the E2E role's verdicts. Where they are read from is `formation.RunsFor(team)` for one
  agent and `formation.RunLogs()` for every place, and `runlog.SourceWith(git)(f, runs)`
  opens one, reading the clone through `git`: `gitread.DefaultBranch{}` outside a
  test. A new reader of run logs takes them from there, never from `[runs]` alone.
- `cmd.WatchRound(ctx, file, notifier, now)` is one round of the watch: the reconcile calls
  it on its timer with `spec.Channel.Notifier(machine.toml's [notify] address)`, nil for none,
  which sends nothing. Nothing else calls it, and never
  the hook.
- The morning report reads `queue.held` and `queue.admitted` events (each with the agent
  and an optional `why`) and `sample` events (`footprint`, bytes) from skein-engine:
  whatever writes the queue and the sampler sends them with `event.Send`. The Engine's
  worker is the sampler: after a round, each `engine.SampleEvery` (5 minutes), it records one
  `sample` event per running agent (`footprint`, `rss`, `cpu_seconds`, `processes`, `unread`).
  Each figure is summed over the agent's process tree only when every process gave it, and is
  left out otherwise; a tree it could not read gets no event, and is said.

## The shapes' contract

The shapes in `internal/app/query/shape`, which the reads hand on, are a contract with its own
rules: every answer carries `schema`; a new field or a new enumeration value keeps it; a field removed, renamed
or retyped raises it. A change to `internal/app/query/shape` lands with its golden files (`make
goldens`) in a commit of its own.

## Standing an agent down and starting it: `cmd.Lifecycle`

Not a registry: `team` and `remove` ask `cmd.Life` whether an agent's session runs and what
it has not saved (`Settled`: the match over every home's list, then the worktree's git
status), to stand it down (`StandDown`: `stop`'s whole stand-down path, `lifecycle_run.go`) and to
start it, on its session or fresh (`Start`: `start`'s, inside the start's guards). The tests in
`internal/cli/cmd/grow_test.go` drive every branch through `fakeLife`;
`TestTheMachinesLifecycleStartsAndStandsDown` and the acceptance flow drive the real
one against the fakes.

## Reading an agent's config

Not an extension point, and the one place an agent's settings are read
from: `config.Load(config.Paths{Roster, Machine})` reads every file,
and `Tree.Resolve(name)` returns one `config.Effective` for a roster agent or an instance of
a kind. Nothing else resolves a setting, and nothing should read `formation.Agent`'s
settings, which are empty for an `[agents]` line. A zero string or number is unset:
Claude's own default holds, and skein passes nothing.

| field | what it is | where it goes |
|---|---|---|
| `Agent`, `Kind`, `Project`, `Runtime`, `Skein` | who, of which kind, under which pin | the brief; `SKEIN_*` in the settings file's `env` |
| `Summary` | the roster line's, or the kind's | the brief |
| `Model`, `Effort` | | `--model`, `--effort` |
| `Context` | already held under `ContextMax` | `--autocompact` |
| `ContextMax` | the strictest ceiling any level set | applied already; shown |
| `ResumeMax` | the cold-resume threshold | the planner |
| `SubagentModel` | | `CLAUDE_CODE_SUBAGENT_MODEL` in the settings file's `env` |
| `Mode` | any mode, `bypassPermissions` among them | `--permission-mode` |
| `Allow`, `Deny` | Claude's permission-rule form | the per-agent `--settings` file's `permissions` |
| `MCP` | the strict set, denied names out; `nil` unset, empty none | one `--mcp-config` file with `--strict-mcp-config` |
| `MCPDeny` | every level's, joined | applied already; shown |
| `AddDirs`, `Plugins` | | `--add-dir`, `--plugin-dir`, each |
| `Account` | a home's label, or `auto` | the session's `CLAUDE_CONFIG_DIR`; the account guard |
| `Priority` | higher first | the admission queue |
| `IdleTimeout` | a duration, or `never` | the reconcile's idle stand-down: `sleep` in the plan |
| `RemoteControl` | on unless a level says not | `--remote-control=` |
| `StartPrompt` | one line | the prompt after `--` |
| `Instructions` | the `.md` of each level, general first, each with `File` and `Digest` | the `SessionStart` brief, inside Claude's 10,000-character hook cap |
| `Limits` | `Cap`, `KindMax`, `TTL`, `Worktree` | the start's guards; `run` |
| `Hash` | 12 hex of everything above | `config.Record` at each start, `SKEIN_CONFIG` in `env` |
| `Sources`, `Notes`, `Unread` | each value's file and line; what a merge did; files not read | `skein config show` |

A start calls `config.Record(e)` before it launches, so `skein config diff` can say what
changed since. A new key is one row in `internal/config/keys.go` (its class, type and the
levels that may set it), one field here, and its row in `Fields`, which `config show` and
`Diff` both read, so a field shown is a field compared. Copy the tests: a row in
`precedence_test.go`, a case in `TestEveryUnknownOrMisplacedKeyIsRefused`, and `task goldens`.
