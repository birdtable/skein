# Testing skein: the gate's tiers

skein's checks are the gate's members, each one line in `gate/members.yaml`, run by go-task
from `Taskfile.yml`. go-task is pinned in `tools/task.mod`, as every tool is:

    go tool -modfile=tools/task.mod task pre-commit   # what is staged, in about a second
    go tool -modfile=tools/task.mod task pre-push     # a branch push; HATCH_HOOK_FULL=1 for main's
    go tool -modfile=tools/task.mod task check        # the push to main's, by hand, in the check slot
    go tool -modfile=tools/task.mod task verify       # before a merge: check and race
    go tool -modfile=tools/task.mod task release-mac  # every member over every package, and fuzz
    go tool -modfile=tools/task.mod task run IDS="race accept"   # members by themselves, judged
    go tool -modfile=tools/task.mod task --list       # the tiers, each member, and the rest

Each hook is one `hatch hook` line that runs its tier: `hooks/pre-commit` runs `task
pre-commit` and `hooks/pre-push` runs `task pre-push`, with `HATCH_HOOK_FULL=1` when the push
carries main. A push of a `v*` tag, and `SKEIN_PREPUSH=full`, is full too.

## By hand, on our own machines

`task machine` runs every test uncached and compares each result with the cached one for the same
tree, naming a package that differs; then the fuzz targets for a minute each,
govulncheck, the secret scan over the history, and a build of the last tag.

`hook-p99`, in `task verify`, holds `skein-hook hook claude PreToolUse`, the small hook program,
to a p99 under 300 ms over 101 cold starts, or says "not measured: load".

`hook-gate`, in `task verify`, and in test.yml as a job `test` waits on (a drain, a tree-wide change, and a change to `cmd/` or `internal/hook/`), holds the hook program, `cmd/skein-hook`, built as the release builds
it (`CGO_ENABLED=0`, `-trimpath`, `-s -w`): no package it, `cmd/skein` or `cmd/skein-plain` links
holds C files, it is under 12 MB, and the best of 21 cold starts is under 50 ms. The best, not a
p99, is judged because a busy runner slows a start and never speeds one, so a start over the limit
in every run is the binary's own; 50 ms is about fifteen times the 3 ms a quiet box measures, which
a hosted runner's noise stays under and a DuckDB init or a sleep in main does not. It says the size
and the limit by name.

## Slots

Where machine.toml declares them, `task check`, a full push E2E did not prove, `task verify` and
`task release-mac` take the machine's `check` slot through `skein job`, and verify and
release-mac take `heavy-test`. Each takes a slot
once and tells what it runs that it holds it (`SKEIN_CHECK_HELD`, `SKEIN_HEAVY_HELD`), so nothing
inside waits on its own caller. A branch push and the commit tier take none of those.

Where machine.toml declares a job named `push`, every push's gate that E2E did not prove waits for
a slot of it first, so pushes side by side stay inside that job's cores. The hook gives the task
two hours, the wait included.

The linter and the binary's build have jobs of their own, so they are not in the tests' queue: where
machine.toml declares a job named `lint`, each golangci-lint run of a full push's `lint` member (linux and
darwin, side by side) takes one of its slots (a branch push's lint is a few packages and takes none), and where it declares `build`, each of `task build`'s
two `go build` runs takes one. A job's `cores` is what a run of it gets as `SKEIN_CORES`, and its `env` table
hands that to the tools (`${SKEIN_CORES}`; docs/configuration.md), so several slots at a low core
count lint and build in parallel without taking the machine. A script
that starts such a run takes the slot itself, since a PreToolUse hook sees only the line a person
typed. Without those jobs the runs go as before. The rows are the machine's owner's to add; for a
15-core machine:

    [jobs.lint]
    slots = 2
    cores = 2
    env   = { GOMAXPROCS = "${SKEIN_CORES}", GOFLAGS = "${GOFLAGS} -p=${SKEIN_CORES}" }

    [jobs.build]
    slots = 2
    cores = 2
    env   = { GOMAXPROCS = "${SKEIN_CORES}", GOFLAGS = "${GOFLAGS} -p=${SKEIN_CORES}" }

skein knows none of these tasks: machine.toml's `own` names the runs that take their slot
themselves, and without it the hook tells an agent to wrap one, which then waits behind its own
wrapper. For this repo, beside the job's slots and commands, a rule for each way the task is typed:

    [jobs.check]
    own = [
      "Bash(task pre-push *)",    "Bash(go tool -modfile=tools/task.mod task pre-push *)",
      "Bash(task check *)",       "Bash(go tool -modfile=tools/task.mod task check *)",
      "Bash(task verify *)",      "Bash(go tool -modfile=tools/task.mod task verify *)",
      "Bash(task release-mac *)", "Bash(go tool -modfile=tools/task.mod task release-mac *)",
    ]

A quick test run takes no slot either: `quick` on `[jobs.tests]` names the runs that `skein job
tests` starts at once beside the queue, and `quick_except` those of them that wait all the same:

    [jobs.tests]
    quick        = ["Bash(go test *)"]
    quick_except = ["Bash(go test)", "Bash(go *...*)", "Bash(go * -race*)", "Bash(go * -fuzz*)", "Bash(go * -bench*)", "Bash(go * -cover*)"]

The `repo-checks` member's timeout is its own, `SKEIN_REPO_TIMEOUT`, else `SKEIN_TEST_TIMEOUT`, which a push hook passes on (180 s unset), not the 60 s of the other test members.

`skein fleet check` warns where each queue's slots x cores pass the machine's cores less 2.

On macOS and Linux a job's command can signal only its own processes (docs/configuration.md, "A job's
signals"), and that holds for skein's tests too. No Mac sets `signals_outside` on `check`, `heavy-test`
or another job that runs tests: machine.toml's jobs are every fleet's on that machine. So a test

- signals only what it started, by the process it holds and never by a number it read;
- runs no setuid program, `ps` among them, which macOS refuses there: go-proc reads the processes;
- skips there only where it needs a process outside the run, by `SKEIN_JOB_CONFINED`, which skein sets
  in a confined run, and never by a command that failed. `TestAJobSignalsOnlyItsOwnProcesses` is the
  one that does. No hosted run is confined, and a skip off its `allowed-skips` list is red there.

## What a tier does

A tier runs its own members and the members of every tier before it, side by side, and every
one of them runs past the first red. It then prints each member's result, the red ones again,
cheapest first, and the skipped ones with why: a member that does not run on this system, one
marked `full` on a branch push, which the push to main runs, every member of a full push whose
tree E2E proved. A member that left no result is red. `task run` runs the members it names by
themselves, full ones too, and is red when one is.

Each member's time is judged by `hatch budget` against its row in `gate/budgets.yaml`. A member
over its limit is red, and a test member names its slowest tests. With the 1-minute load above
0.7 of the CPUs (7.7 on 11), the time is "not measured: load", never judged by a higher limit. Where the system keeps no load average (Windows), the share of the CPUs
that was busy stands in for it: above 0.7 in the half second after the member, or on average while it ran, the time
is not measured. The average while it ran counts for a scan or a format alone, since a test, a lint or a build fills the
CPUs itself. A member red for its time says first that it found nothing wrong; one that found something is red at any
load. A limit only falls:
a rise needs a line `budget <id>: <reason>` in the change file, which the `budget-rise` member
checks.

## The silent budget

What a quiet fleet costs while nothing happens in it: CPU at rest, wake-ups, processes per tool
call, rows an hour and memory. Each figure's limit and the design's target are in
`internal/tooling/perf/silent.json`. The hosted budget run (`ci:budget` on a pull request, or
`gh workflow run budget-run.yml`) measures them on a real Engine and its skein-database over ten minutes, a row for each process, prints the table
in the job summary and fails on a figure over its limit. A figure with no limit is printed and not
held; a table with no limit of its own is held to `*`, no row at all. `agent_shown`, what a screen
shows of each agent, is written over in place and gains no row by it, so its figure is the values
written since the window began, by the time each one holds: none in a quiet fleet. `memory_mb` is read
with the fleet's database open. `memory_idle_mb` is read last, with both programs started again: the run lets the fleet
go, waits for skein-database to close its database from disuse (ten minutes and a look), and reads both three minutes
after. It is unread, and red, where the database stays open or is opened again. The limits are the hosted
Linux runner's numbers: a run on another system prints beside them and says nothing of a red.

Each side runs on a runner of its own, and GitHub hands out more than one kind of CPU. The table
says which (`runner CPU:`), and the diff shows the line only where the two sides differ. Read it before
you compare `cpu_core_pct` across the sides: a slower CPU reads as a dearer Engine. So that figure's
limit is by CPU model (`limit_by_cpu`), named as that line names it: the highest hosted reading of
main on the model plus a quarter, rounded up to two places, or less. On a model with no limit the table prints the figure and says `not
held`, naming the CPU, and the run is not red for it: add the model once a run on main has read it. A
CPU that could not be read is red. Wake-ups are a count, which moves less with the machine, and like
every other figure they have one limit on any CPU.

The same run then builds a regression into skein-engine and skein-database
(`internal/tooling/acceptance/testdata/silentplant.go.txt`, by `go build -overlay`) and fails where
a limit lets it through. A limit raised past what the plant adds is red there. A change smaller than
the room between a figure and its limit passes: one more wake-up a second does, on an Engine that
makes several of its own.

A limit only falls: the change that earns it lowers the number in `silent.json`, to what the run
measured plus its noise. A new figure comes with a judge and a planted regression its control goes
red on, in `internal/tooling/perf`'s tests, which the `silent-controls` member runs, and a row in
the plant and in `silentPlants` where a program's own code can move it.

## The started budget

The silent budget reads the two programs that stay. This one counts everything skein runs, with 44
agents: first at work, then idle at their prompts. Its figures are in
`internal/tooling/perf/started.json`, a row each for the Engine, skein-database, the hook processes,
the processes that wait beside idle agents, the job starts, `skein fleet show`, and their sum. CPU is
what each process took, read from the system as it ended; memory is the mean of twenty reads. A part
that could not be read leaves the sum unread, never smaller.

The hooks are the program and arguments of the `hooks.json` in the plugin `skein fleet start` gave the
sessions, so the run starts what a session starts, `skein-hook` included, and says which program each
event runs.
In the busy window each agent makes a tool call, or ends a turn, every ten seconds, its session
writes on in its transcript, and eleven jobs start a minute. A hook that refuses or fails, or an event
with no row in the fleet's database afterwards, fails the run. `calls_late` counts the calls begun over
a second late; its limit is 0, held at the full size alone, since a runner that falls behind costs less
than a fleet does. `p95_ms` and `p99_ms` are the times 95 and 99 in 100 of the hooks end
within, from the process's start to its end, since a session waits that long at a tool call. The first
is steady from run to run (12 to 19 ms), and its limit is under the 54 ms v0.7.0 took. The second is
not: of thirteen runs twelve read 16 to 30 ms and one 77, so its limit is over that one, and finds
hooks that wait behind another write, which took 604 ms and more.

After the work the agents stay idle for six and a half minutes before the rest is read. In that time two
of the Engine's full passes let go of the transcripts gone quiet, which costs once. The run prints what
it cost in a table of its own, with no limit, so the rest holds only what an idle fleet pays for good.

The limits are set from ten hosted runs of v0.8.2, nine of them for the rest. Each is the highest
reading and a quarter more. CPU has a limit for each model of runner it was read on, since the same code
costs more on one than on another; on a model not listed the run says the figure is not held. Two runs
on one model read the busy database a third apart, so a model read once has half more, and so has CPU at
rest: its window holds five of the Engine's passes, one a minute, and one more or less is a fifth of it.
After a release a limit only falls, and `TestTheStartedLimitsGoRedOnEachFaultOfV081` holds each under
what the fault it is for measured.

A process that waits beside an agent may start another to look, whose CPU no read of the live process
shows. So at the end each idle agent is sent a note, and the run says what its wake-up cost: the CPU of
the wait with all it started, and the time from the send to the wake.

The fleet has a history like a real machine's: a ledger of 100,000 rows with one scheduled check that
came due, 40,000 job runs, and transcripts of the size Claude writes. A cost that grows with any of
them shows here, and not in the silent budget, whose fleet is new. `SKEIN_BENCH=1 go test
./internal/tooling/acceptance -run '^TestTheStartedBudgetHoldsEveryProcess$' -v` runs a small form
in about five minutes, which prints the table and holds no limit.

## Which packages a push tests

`task select` prints them. gta lists the packages the change reaches from `origin/main`: each
changed package and every package that imports it. It is handed the changed files read from the
branch's fork point, so a branch that merged main tests only its own change. Beside it, the Taskfile's policy adds what
gta cannot see:

- a build input (`go.mod`, `go.sum`, `Taskfile.yml`, `gate/`, `tools/`, `hooks/`, the fixtures)
  selects every package;
- `.golangci.yml` is lint's alone: no test is selected for it. A branch push lints the packages
  its Go files are in, whole, against the preset's pinned revision, so a config change alone lints none; every package and every line is a full push's and
  the hosted static job's;
- a document or a change file (`docs/`, `.changes/`, any `.md`) adds the tests that read the
  tree: `tooling/register`, and every package whose tests run `git ls-files`;
- a change that reaches `cmd/skein` adds every package that builds the binary through
  `tooling/clitest`;
- any other file that is not Go adds every package whose tests name it: a change to
  `gate/exemptions.yaml` alone selects `tooling/repo`, whose test reads it.

What a branch push runs of the tests is smaller than that selection: the repo's own checks
(`repo-checks`) only where the push changes a path `gate/repotests.txt` names, so a push of Go code,
docs or change files alone runs none, and a push to main, of a `v*` tag, `SKEIN_PREPUSH=full` and
`task verify` run them all. The whole-tree rules (the layers, R7's words over every file, the
register's rows) are then the drain's hosted run's, where a red is one re-cut. A branch push also
runs the tests it adds or changes (`new-tests`, `gate new-tests`): each Test function a changed
line or a removed one falls inside, its doc comment included, ten times with `-shuffle=on` on its
own package, judged by name, so a name that ran fewer than ten times is red ("none ran") and one
that skipped is said. Every test runs twice first, and one whose run took over 5 s (an acceptance
case runs the binary, 30 s a run) is not run again: its two runs still shuffle it among its
package's and after itself, and the member says it with its time and its count. A changed helper
does not bring in the tests that call it. No test changed is green at once; `task new-tests RACE=1` is the same run under the race detector, the drain's.
Beside a live fleet (the Engine's lock is held, or can't be read), `new-tests` leaves out the acceptance suite and every
package whose tests import `enginetest`, says which, and leaves them to the drain's hosted run.
Each counted test is printed with its seconds over all its runs (`took: ./pkg TestX 2.50 s over 10 runs`).
The drain's runs in twenty jobs side by side (`ci-new-tests-1` to `-20`, `PART=k/20`): the changed tests are dealt to
the parts by the seconds `gate/testtimes.txt` lists, the heaviest first, each to the part with the least time so far,
one not listed counting as 1 s. A row is `<package> <test> <seconds>`, from a run's `took:` line; with none listed the
tests, sorted by package and name, are dealt in turn. Each runs in exactly one part, shuffled among that part's tests of
its package; a part with none says so and passes, and each has the budget and the 10 minutes of the one job before.
10 minutes is the most go-lib gives a job, so a drain that outgrows its parts takes more of them.
Each run has `NEW_TEST_TIMEOUT` (90 s) of its own, so each go test holds its runs times it: a
loaded machine slows the check and does not fail it, and a new test's speed is held where runs are
unloaded, on CI. Its budget (`gate/budgets.yaml`'s 20 s for each head the push carries: a
drain's first-parent merges since its base, and 1 on a branch with none) judges the time its quick
tests took, each run's own as go test reports it, and not the slow tests, the package builds or
`TestMain`'s warm-up; its last line says both, as `new-tests: tests 33s of 80s (4 heads); wall 69s
(builds and warm-up)`. The 5 s a run that makes a test slow is the same for every head.

A program a test runs (skein, skein-engine, a stand-in) is built once a process by go-testkit, on
first use, so build it in `TestMain` before `m.Run` starts the time limit (`clitest.Warm`,
`standin.Warm`, `enginetest.Warm`): the first test then does not pay seconds of build on its own
clock. A case that waits on a fleet's rounds through the binary sets `SKEIN_WATCH_POLL` (a duration,
10 ms at least) in its env, so its loop reads for a change that often, and not only when it is told
of one or a minute has passed.

No test's Engine outlives its run. `enginetest.Start` stops it as the case ends, which a panic off the
test's goroutine and go test's time limit never reach. So before `enginetest` puts skein-engine beside
skein it starts a reaper (`enginetest/reaper`) in a session of its own, which waits for the test binary
to end and then ends every process whose program is in the run's temp folder. A `TestMain` that uses
`enginetest` returns `enginetest.Reaped(m.Run())`, which does the same before the folder is removed.

The packages that read the machine (the adapters, the binary's runners, and the lists
`tooling/repo` keeps) run uncached in `tests-machine`. The rest run in `tests`, where go's
cache holds a package nothing changed.

## Tests on Windows

One test runs on Windows in every drain: `ci-update`, there the programs' replacement while skein-database runs
([releasing.md](./releasing.md)). No other push, pull request or release runs a test there. `windows-tests.yml` does, by hand
(`gh workflow run windows-tests.yml`), on a hosted runner: `task windows-tests` runs each package
`gate/windows.txt` lists, under the seconds its row gives it. The run is red on a failed test, on a
skipped one, and on a package none of whose tests passed, so a test that skips because the runner lacks a
program never reads as green. It is red too on a package that never ran, by name, and on a list with no
row or a row that is not a limit and one package.

A package joins the list once a hosted run was green on it. `-f packages="./internal/x ./internal/y"`
tries packages in the list's place, each for at most the 7 minutes the call gives a go test. The job has
10 minutes in all, so a list that outgrows them is tried in parts.

## A test's temp folder

A test makes its folders with `isolate.TempDir(t)` (`internal/tooling/isolate`), which is
`t.TempDir()` with its links followed. On a Mac, TMPDIR can sit under a link (`/tmp` is
`/private/tmp`, `/var` is `/private/var`), and code that follows links, such as
`registry.Register` or `confine.Resolve`, then prints a path the test never wrote. Three drain
proofs went red on that. An agent whose TMPDIR is under no link never
sees it. With the helper, the test's path and the code's are the same string on any TMPDIR.

The branch push holds this without running a test. `gate tempdirs` counts each changed test
file's bare `t.TempDir()`, `os.TempDir()` and `os.MkdirTemp("", ...)` calls against
`gate/tempdirs.txt`:
- A file with no row is allowed none, so a new test file never edits the list.
- A file above its row is red, naming the helper.
- A file below its row is red too: lower or remove the row in the same change, so the list only
  falls.
- A row whose file is gone is red, so a change that moves or renames a test file with a row
  moves its row in the same change.
- Only `go run ./internal/tooling/gate tempdirs -write gate/tempdirs.txt $(git ls-files '*_test.go')` raises a row: it counts the list again from the tree with the check's own count.

A test that means to run under a link, like a folder guard's, keeps its bare call, and its row
says `link`. What the scan can't see: a path from the HOME and state folders `testkit.Main` sets,
and a literal `"/tmp"`.

## What a system alone knows

A system's own folders, programs, environment variables and name belong to a platform library, in
product code and in tests (arch.ports.24). `/etc`, `launchctl`, `LOCALAPPDATA` or `linux` written in
skein is a fact skein has to keep right by itself, on systems the writer may not have.

`gate oswords` reads every tracked Go file, and the Taskfile and scripts, on every branch push. It parses each file, so a comment
is not a hit, and a word split over a `+` is read whole, through constants too. Three files hold it:
- `gate/os-words.txt` is the table: each word, how it matches, why it is there and what to use instead. It grows.
- `gate/os-list.txt` has a row for each product and tooling file and word, with its count and what removes it. It only falls.
- `gate/os-list-tests.txt` has a row for each test file: one count of all the words together, and why they stay. It only falls too, and a row with no reason is refused.

A file that carries a system's own code (its file name or build line is one system's, it reads
`runtime.GOOS`, imports `syscall`, or names `/proc` or `sysctl`) also has a row in
`gate/exemptions.yaml`, which gragas reads. The same check holds those rows: a file with such code and
no row is red, and so is a row whose file has none.

A count is exact. Above it is red, naming the line and what to use. Below it is red until you lower
the row. All three files are also held to the ones at the fork point, so a branch can't add a row for
itself. These may still bring one:
- **A new word in the table** brings the rows for what is there today. It frees no other count.
- **A file that moved**, as git reads a move, takes its rows along, never more than it had.
- **A file that was split** shares its count with the new file, in its folder or below it. The two together may not rise.
- **A new test file** is allowed none, except for a word the table lists as waiting, today XDG's variables. Another
  test that went or fell gives it nothing.

These rows of the table are for tests alone:
- **HOME set without USERPROFILE.** Windows reads the second. `isolate.Home(t, dir)` sets both.
- **An XDG folder set without LOCALAPPDATA**, for the test's own process. Take the folder `dirs.ReadHere` gives: it
  is the tests' own already. This one does not wait in a new test file, though the variable's name does.
- **An Engine started by hand.** Its socket is in the runtime folder, and a socket's path is short on Linux
  and macOS and not on Windows, so a folder that is too long is green on one and red on the others. A test
  starts the Engine with `enginetest.Start`, and runs `fleet init` through `clitest`: each gives the case a
  short folder of its own. A test that sets `XDG_RUNTIME_DIR` itself, starts the Engine's program or runs it
  in its own process, or builds skein or the Engine again is a hit. Handing on the folder `enginetest` gave is
  none. The check can't see `clitest.Binary` run by hand, nor a socket a test opens in a long folder.
- **A path compared with text written with `/`.** Turn the path over with `filepath.ToSlash` first.

The check also reads each Taskfile and shell script. A program that `go build -o` names there ends in
`{{exeExt}}` (`$(go env GOEXE)` in a script), since Windows starts no file without `.exe`.

`filepath.Separator` is a hit only where it is compared with a fixed character, since that asks which
system this is. Splitting, joining and trimming a path with it are fine. The check follows it one
step into a function it is given to, and no further. A place it misses that you know of gets a row
with a count of 0, which allows nothing and says why the check can't see it.

A value can be the system's name in other words: the login service's kind, whose paths a line holds, or a
library's constant that differs by system, as `appdirs.HomeVar`. Outside the adapter that owns it, naming
or comparing one is a hit, and so is each reading of a variable, or of a function of the package, that
holds the answer. Ask the library or the adapter for what you need to know, such as `Ways()` of the login
service, and name the variable for that. The check doesn't follow an answer into a field, a second
variable or another package. The comparison it starts from is a hit there too.

A new row of the table needs a plant that is red for it. Where the word is a plain one,
`TestEveryOSRowHasARedPlant` makes it. Where it is a pattern, or the match reads the code, add one to
`internal/tooling/gate/testdata/oswords`, with the near miss beside it.

In a test, take `clitest`'s environment for a run of skein, `enginetest` for one with an Engine, and
put a path or a line that is only read under `testdata`, which the scan skips. After a merge, `git
ls-files | go run ./internal/tooling/gate oswords -write` counts both lists again. It leaves
a new row for you to word.

## Adding a member

1. Add its line to `gate/members.yaml`: its id, tier, kind, task, cost, systems, network, and
   `full: true` if only the push to main runs it.
2. Add its limit and reason to `gate/budgets.yaml`.
3. Add its task to `Taskfile.yml`, calling `member` with its `ID` and `CMD` (and `JSON: '1'`
   for a test member that writes `--json`), and add it to its tier's and each later tier's
   `deps`.

The tests in `internal/tooling/gate` hold the three files to one another. They also check
that no line calls a script, a `.sh` file or a POSIX tool: go-task's own shell runs every line
on every system.
