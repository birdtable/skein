# AGENTS.md

**skein** keeps a fleet of AI coding agents to the roster the fleet wrote
down: each agent declared once in `skein.toml`, started through a launcher (tmux or
Superset), briefed on who it is as it starts, and stopped when it goes idle with its work
pushed. Claude Code is the only runtime today.

**The CLI starts and stops a roster through tmux or Superset.** `skein fleet start -n`, `skein fleet start`,
`skein agent start`, `skein agent run`, `skein agent stop`, `skein agent pause`, `skein agent send`, `skein agent send --held`, `skein fleet init`, `job` and `prune` are built, inside R4's guards; how
to add to them is [docs/extending.md](./docs/extending.md). tmux and Superset run, one
fleet can mix them (`launcher` in a kind's or an agent's file, and machine.toml's `[launcher]` over them all on its machine), `claude --bg` is a stub that runs nothing (it says what it would
run). A tmux that reports a crashed pane as exited 0 (psmux v3.4.0, a Windows PC's) still hosts sessions: the launcher's
probe finds it at the first start, each session is marked, and its exit status is unread, never 0 (R5, docs/wsl.md).

## Setup, build and test

- Go 1.27 (`go.mod` pins the toolchain). No other install: `go build ./...`.
- The owner's shared Go plumbing is public modules, one repo each: skein takes go-files' `write`,
  go-run's `version` and go-proc, so a public `go install` fetches nothing private.
- Every `task <name>` here is `go tool -modfile=tools/task.mod task <name>`: go-task, pinned in
  `tools/task.mod` and run from the clone, never installed. `task build` builds the four programs into the clone, stamped with the version, `task install` puts them on PATH and `task clean` removes them.
  A tier runs its members side by side, at most `SKEIN_GATES` at once (6 when unset, go-task's
  `--concurrency`), past the first red, and `gate summary` then lists the red
  ones, cheapest first, and what skipped and why. A member's own task ends 0, so its tier runs on;
  a red one says so in its last line and names `task run IDS=<member>`, which judges it (exit 1 on
  red). `gate/members.yaml` names each tier's members,
  `gate/budgets.yaml` their limits, and `task --list` every task:
  - `task pre-commit`, the commit tier, as `hooks/pre-commit` runs it: conflict markers, gofmt and
    gitleaks over what is staged, in about a second, with no slot.
  - `task pre-push`, as `hooks/pre-push` runs it. A drain branch's push (`drain-*`) runs gofmt,
    the secrets scan, R7's words in the messages no origin ref holds yet and the merges' subjects alone (`tier-drain`), since the drain's proof is its own check, and with main
    in the same push it is full. Any other branch push runs static checks that take seconds, and
    of the tests only the repo's own checks (`repo-checks`, `gate/repotests.txt`), and those only
    where the push changes a path the table names: the tests of `internal/tooling/repo` and the
    licence check when it changes the Taskfile, `gate/`, `hooks/`, `.github/`, `go.mod`, `go.sum`,
    `tools/`, GoReleaser's config or that package's own folder; those of `internal/tooling/gate`
    when it changes the Taskfile, `gate/`, `hooks/`, `tools/` or the gate's code; those of
    `internal/tooling/register` when it changes the register. A push of Go code, docs or change
    files alone runs none of them: the drain's hosted run holds the whole-tree rules (the layers,
    R7's words over every file, the register's rows), and a red there is one re-cut. The tests
    the push itself adds or changes run too (`new-tests`): each Test function whose own lines
    changed, ten times in a shuffled order on its own package, so a test that leans on another's
    state or its own earlier run is red at the push and not first in the drain (`task new-tests
    RACE=1` adds the race detector, as the drain's hosted run takes it); a test whose run takes
    over 5 s, an acceptance case, runs twice, said with its time, which its budget leaves out. A push
    to main, of a `v*` tag, `SKEIN_PREPUSH=full` and `task verify` run them all. On a machine whose
    machine.toml sets `[push] gate = "light"` (`SKEIN_PUSH_GATE=light` for one push), a branch push
    the hook runs leaves the members marked `compiles` (`repo-checks`, `new-tests`, `os-files`,
    lint) to the drain's hosted run (its go test of every package, `ci-new-tests-1` to `-20`, `ci-os-files`,
    its lint), and the summary names them as left to hosted CI; unset, it runs them (docs/configuration.md). Then whether the clone is armed (`hatch hook armed`), R7's
    words in each pushed commit's message (`hatch names`), no merge no origin ref holds
    whose subject names an agent's `skein/` branch (`merge-subjects`: make it again with
    `git merge --no-ff -m "merge main"`), no `docs/register` row still
    holding the `PR_LINK` placeholder, the change file a moved parity golden or a raised
    limit owes, no test file making more bare temp folders than its row in `gate/tempdirs.txt`
    (`gate tempdirs`: a new test takes `isolate.TempDir(t)`, the folder with its links followed,
    docs/testing.md), no Go file built on some systems and not on others without its row in
    `gate/exemptions.yaml` (`gate osfiles`: `go list` for darwin, linux, freebsd and windows, cgo off, no
    compile and no test), no Go file naming what a system alone knows (its folders, programs, variables or
    name) and no Taskfile building a program with no `{{exeExt}}`, past its row in `gate/os-list.txt`, or past a test file's count in `gate/os-list-tests.txt`,
    and no file with a system's own code without its row in `gate/exemptions.yaml`
    (`gate oswords`, the words in `gate/os-words.txt`, docs/testing.md), secrets, gofmt and golangci-lint over the changed packages whole, against the preset's pinned revision as the full push lints (dupl compares a new file with its old siblings)
    (the shared lint preset, for linux and darwin, a finding is red; `task lint-counts`
    counts every line), the gate in a slot of a `push` job where machine.toml declares one (a full push also takes
    `check`, and its lint a `lint` job's slots, docs/testing.md, Slots), and
    actionlint over the workflows (`task actionlint`). Such a push reads its change against the
    nearest of origin/main and the origin drain branches, so a branch stacked on a drain checks its
    own commits and not the drain's, and golangci-lint keeps the account's one cache, so a fresh
    worktree does not lint cold. Its members take 10 s together (`tier-pre-push` in
    `gate/budgets.yaml`), and a push that takes longer says `OVER BUDGET` with the longest member,
    whatever the load; the line refuses nothing. A push to main or of a
    `v*` tag, or `SKEIN_PREPUSH=full`, reads against origin/main, lints every line, runs `go vet`
    and adds the members marked full (`go mod verify` among them), each of
    them in `task verify` too: `go test` of the packages the push reaches under a 60 s timeout, no
    race, the acceptance suite, the help screen's test
    three times in one process (`task repeat`), each `tools/*.mod` tidy (`task tool-mods`), the build
    and vet for every system skein ships or keeps building (`task vet-cross`), the tests over every
    tracked file (R7, the register's rows), the golden files, govulncheck and the build. The packages are `task select`'s: what gta
    says the change reaches, read from the branch's fork point from main, so a merge of main adds
    none of main's, and the tests that name a changed file that is not Go. A Go build input
    (`go.mod`, `tools/`) reaches every package, and so do the gate's own files (`Taskfile.yml`,
    `gate/`, `hooks/`) and the release's and the secrets scan's config. That push takes the
    machine's `check` slot, unless a proof has covered its tree (`skein proven <tree>`, and on a push carrying a `v*` tag also `skein proven --hosted`, the drain's hosted proof of the tree), when every
    member skips. `task check` is the full push by hand, in the slot.
  - `task verify`, required before a merge: check's members, the race detector, the
    linked-TMPDIR run. It also holds the hook's p99 under 300 ms
    (`task hook-p99`, not measured where the load is above the CPUs), send's and status's p50 over 31 agents under 200 ms, the world kept by the fleet's loop (`task kept-p50`, not measured there either), and `task hook-gate`: no C code in `cmd/skein`, `cmd/skein-hook` or `cmd/skein-engine`, and the small hook program's size and best start. It runs every
    member whatever goes red, and takes the check and heavy-test slots once, for the whole run, so
    no member inside takes one again (`SKEIN_CHECK_HELD`, `SKEIN_HEAVY_HELD`).
  - `task release-mac`, the release tier: every member of every tier over every package, and every
    fuzz target for 10 seconds, gitleaks over the whole history, the release archive built as a
    snapshot and run in a home of its own, and the licences (Releases, below).
  - Where skein is installed and machine.toml declares the jobs, `task check`, the full
    push, `task verify` and `task release-mac` take the `check` slot (`slots = 2`), and verify and
    release-mac take `heavy-test`, each through `skein job` and
    once; elsewhere they simply run. The Go tools,
    go-task, golangci-lint, govulncheck, gitleaks, actionlint and hatch, are pinned each in its own `tools/<tool>.mod` and
    `.sum` and run as `go tool -modfile=tools/<tool>.mod <tool>`; the tiers build
    the pinned gitleaks, stamped, into the clone's `.tools/bin` and touch nothing outside it, copy hatch, gotestsum and golangci-lint there from the build cache, which other
    checkouts' builds write, and run those copies, and `task secrets-history` runs it by `hatch secrets` over HEAD's history and the
    tracked files, and GoReleaser is fetched there by hatch and checked by the sha256
    `tools.yaml` holds (`task goreleaser-bin`), and so are resvg and rcodesign (`task nameplate-tools`), with which
    go-nameplate's command packs the names and the icon.
- `go test` runs under 4m (test, race) and 5m (accept). A loaded machine sets `SKEIN_TEST_TIMEOUT` and
  `SKEIN_ACCEPT_TIMEOUT` in its environment, never in a commit; the test members and the pre-push hook take them.
- The long runs by hand: a shuffled suite (`task shuffle`) and a flake hunt (`task flake-hunt`), each with when to run
  it and who does, are in docs/releasing.md, "Long-run checks, by hand".
- `task fuzz` runs every fuzz target for 10 seconds, `task fuzz-long` for a minute each.
  Every parser of something skein did not write has one: Claude's list, its records, its
  transcripts and its settings, cswap's files, `skein.toml` and `machine.toml`.
- `task vet-cross` builds and vets for Linux, and for freebsd on amd64 and arm64 though no archive ships for it, and for windows on both, and `task check` runs it. No tier runs Docker.
- `task accept` runs the commands through the real binary (`internal/tooling/acceptance`,
  `internal/tooling/clitest`), with Claude's records in a temp folder: exit codes, what goes to
  which stream, and that a dry run writes nothing.
- `task register` prints the register as one table from its rows in `docs/register/`; the
  register's tests refuse a row that is not whole. `task register-split` turns a `docs/register.md`
  a merge brought back into rows.
- `task goldens` writes the shapes' golden files again. `task goldens-check` is the gate: the same packages
  (`GOLDEN_PKGS`) compare with `SKEIN_GOLDEN` emptied and a `git diff --exit-code` over the golden
  folders fails naming a file that moved; it never writes.
- `task schema-ddl` writes the record schema's DDL, each dialect, into `schema/ddl/testdata`
  (`postgres.sql`, `duckdb.sql`, and `references.sql`, the query per relation that
  checks it where DuckDB holds no key), and `task goldens` runs it too. `goldens-check` compares them
  (`TestGolden`) and runs the generator's `-check`, which renders in memory, writes nothing and
  fails naming a stale file and its first differing line.
  `postgres-expected.sql` and `schema/record`'s column files stay the separate check of the
  columns.
- `task screens` draws the README's pictures again from what the commands print; the tests
  fail while one is stale.
- `task release VERSION=vX.Y.Z` batches the change notes on the release's last drain (a `drain-*` branch), then, on main, runs the Mac's tiers and tags: the local way to the tag, which the release workflow does not need. Never pushes.
- `task hooks` (`hatch hook arm`), once per clone, the one way to arm it: it installs
  origin/main's hooks where git runs them. A start arms the repo's main clone, whose hooks its
  worktrees share, where it is not armed (`lifecycle.ArmStep`).
  `task armed` (`hatch hook armed`), a member of every push, fails in a clone that is not armed.
  Each hook is one committed line that hands its tier to go-task under `hatch hook`: the task
  gets an allowlisted environment and the names the line keeps, pre-push runs each pushed tree once,
  in a throwaway worktree where it is not the clean HEAD, and a push that only deletes runs
  nothing. What it runs depends on the ref: the
  full members on a push to `main` or of a `v*` tag, the branch members on any other ref (the
  tiers, above). A branch push runs no test but the repo's own checks. arch.ports.24's scan over every Go
  file (`os-words`: a system's file name, a `//go:build` naming one, `runtime.GOOS`, a `/proc/`
  path or sysctl needs its row in `gate/exemptions.yaml` too, and those rows only fall) runs on
  every branch push, a light one included, and in the drain's hosted run (`ci-os-files`).
- The tests inherit nothing of the run that started them: every test package exits its `TestMain`
  with go-testkit's `testkit.Main`, keeping make's switches by name (an environment of only what it lets through: no
  `SKEIN_` or `GIT_` variable of the agent or lander, and a HOME of its own), which `testkit.RequireMain` holds for every
  package on every system, and a child is given `testkit.Clean(os.Environ())`, never `os.Environ()`, which a repo test refuses. Each case's runs of the binary have a HOME of the case's own, and two cases running side by side given one home folder (HOME, the XDG config and state folders, Claude's config home) fail, naming it, through `testkit.Claim`.
- The tests never start, stop or type into a session, and never run `claude`, `tmux` or
  `superset`. A launcher test hands the launcher a Runner that records, or runs
  the fakes `SKEIN_TMUX` and `SKEIN_SUPERSET` name (skein's Go stand-ins, `internal/tooling/standin`). The
  calls that read Claude (`claude --version`, `claude agents --json`) run, under `go test`,
  only the fake that `SKEIN_CLAUDE` names (`internal/tooling/standin`),
  which prints fixtures; `internal/adapters/runtime/claude` refuses the machine's own in a test.

[docs/testing.md](./docs/testing.md) is the one guide to writing, moving and changing a test.
A test's timeout detects a hang; a member's time budget is its row in `gate/budgets.yaml`. `task
pre-push` runs before a push, and `task verify` before a merge.

## Releases

**Every install is a release**: an annotated `vX.Y.Z` tag on main, with a plain-words
entry in `CHANGELOG.md`, newest at the top. [docs/releasing.md](./docs/releasing.md)
says how one is made, what it holds and how to check a download. Below 1.0, a feature raises the minor number and a fix the patch number. The
build takes its version from the tag (`git describe --tags --match 'v*'`), and a build no
tag reaches is `v0.0.0-<commit>`.

`task release VERSION=vX.Y.Z` refuses anything but a clean main: the branch, or a detached HEAD
at the commit origin/main holds after a fetch; any other commit is refused, naming what main is.
Without VERSION it takes
[changie](https://changie.dev)'s next patch. A release candidate, `vX.Y.Z-rc.N`, batches keeping
the change files, so vX.Y.Z's own batch takes them all and drops the candidates' notes, and is
published as a GitHub pre-release (docs/releasing.md). Every change to the program skein ships carries a
change file in plain words under `.changes/unreleased` (`changie new`), or a line of reason in
`.changes/none/<ticket>.md` where a person running skein would notice nothing; a test in
`internal/tooling/repo` holds a branch to it. Without the version's CHANGELOG entry,
the release batches the change files into `.changes/<version>.md`, merges `CHANGELOG.md` from
`.changes` (a test holds the two equal) and stops: read it, commit, run it again. The batch rides
the release's last drain as its final commit: on a `drain-*` branch the release batches and
stops, nothing merges onto the drain after it, and the drain lands on main with its tree, so its
proof is the tag's tree and no second proof runs. A fix that lands on the drain after the
batch adds its line to `.changes/<version>.md` by hand (then `changie merge`) or a `.changes/none`
reason, which the repo test takes in place of a change file; a change file that comes anyway is
merged into the batch when the release runs on the drain again, keeping the opening a person
wrote, and on main a waiting change file refuses the tag, named. With the entry, on main, `task release` runs the Mac's
tiers, `task release-mac`, and makes an annotated tag, and stops there.
`task release-mac` is one fan-out after one build, each step once and side by side: every gate,
race and the linked-TMPDIR run. Where the Linux box
proved the tree's Go tiers (go, race, accept, lint, fuzz), as
`SKEIN_GO_PROVEN=<tree>` or a verdict `skein proven <tree>` reads,
the Mac runs `task release-mac GOPROVEN=1`: the members the proof doesn't name. A proof of another tree, or of this one with changes
beside it, refuses, naming both trees, and so does a proof line with no `fuzz-long=<s>`. It builds and publishes nothing and never pushes. changie is pinned in
`tools/changie.mod` and run from the clone, never installed. The release task holds the steps.

**How a release is made.** A drain's pull request is proven by its hosted `test.yml` run, and
that run is the tag's proof: `proof` and `proved`, which keeps the `proved-tree-<tree>`
artifact. With that run green and the drain landed on main with its tree, a person makes the
annotated tag on main with `tag.yml` (`gh workflow run tag.yml --ref main -f tag=vX.Y.Z -f sha=<sha>`,
by birdtable/ci's `tag-push.yml`; `task release` runs the Mac's tiers first, and no tag is pushed from a Mac), which starts no
build. Then they start two workflows by hand, each naming the tag: `release.yml`, which builds and publishes; and `module-live.yml`, a caller of birdtable/ci's
`go-module-live.yml`: `go install` of the tag on a clean ubuntu and macOS runner (the binary must
report the tag), the first fetch of the version through the Go module proxy and its page on pkg.go.dev
(the proxy keeps what it first sees of a version for good, so only a tag meant to be public). Hosted runners build and publish: no local machine does,
and a Linux box's proof (`task proof-go`, read by `skein proven`) is not what the workflow
reads.

**What runs where.** Each tree is proven once: a builder's head on its own machine (the changed
packages' tests and lint, under `skein job`), a drain's tree on hosted runners, and main's tree is
the drain's. A pull request, not a drain's, that changes only the workflows and the repo test over them runs
nothing, labelled or not. A builder's pull request runs no `test.yml` job unless it carries the
label `ci:full`, given once to a change of `.github/`, packaging or OS-only code; each later push runs it again.
A draft runs no test, `ci:full` or not, and its `verdict` is red with `ci:full` (`draft: no test ran`).
A drain's pull request (and one labelled `ci:full`) once it is not a draft runs `test.yml`'s `test` (go test,
then `gate/race.txt`'s packages under race, and the hook gate), `static` (gofmt, vet, lint, actionlint, the
modules, and vuln and licences when the modules change), and `proof` (vet and build for every system and the linked-TMPDIR run), and `proved` records its tree;
its `ci-engine-link` links `skein-database` on an arm64 runner in `release.yml`'s `engine-image`, as the release does, and says how many entries its table of addresses holds; a push to main runs only `cache`, which writes the caches
the next drain reads, and a `v*` tag runs only `verdict`, which finds that tree's green proof.
`gate/domains.txt` places every package in one domain, and the jobs are named for it: `go test engine`, `race cli fleet`,
`static facts`. `.github/scripts/changes.sh` says in its log what each job runs for, or that it is left out: a run that is
not of a whole tree runs the domains of the packages the change reaches (`task select`), vet and build only for OS code,
the linked-TMPDIR run only for kernel, facts or adapters,
and everything when a file or package can't be placed.
Its `ci-update` updates a running fleet from the last release to this tree and back, on Linux and macOS, and on Windows, whose hosted runner is elevated (R6), replaces the programs alone: the one test of a drain that runs off Linux.
A drain's proof is the whole tree with race, on Linux: `ci:full` carries `ci:race-all` (race on every reached package, a job a domain) with it, through the call's
`label-implies`; `ci:os` (go test of every package on macOS, in one job) is a label of its own, and either label alone gives its part to a pull request. macOS and race on every package (a job a domain) are also in
`long-runs.yml` every night, with the store's writer for five minutes, fuzz, vuln, licences, every commit's
secrets and the release dry run, which reports and never holds. The release workflow runs no go test: macOS, arm and Intel, is tested by `long-runs.yml` alone, and the release holds the macOS archive to its install check. `flake-hunt.yml` runs
one test many times by hand; the week's flaky tests and the long fuzz are birdtable/ci's
go-flake-hunt and go-nightly. `public-text.yml` is the org's
check of what a pull request publishes, on every pull request, a draft too, since a draft's text
is public once pushed: when it is opened, reopened, labelled or marked ready, on an edit of its title or body, and on a
push only where `test.yml` runs on one (a pull request labelled `ci:full`); any other push is the push hook's to check,
and its skipped run cancels nothing. A pull request's `test.yml` run starts when it is labelled, marked ready or pushed to; opening
and reopening start nothing. A push runs jobs only on a pull request labelled `ci:full`; a push to any
other, a drain's included, leaves a run that skips every job. A drain still a draft runs nothing, and marking it ready
starts it. A push to a ready drain without `ci:full` proves nothing, so `test`, `static` and `proof` are red at its head
(a skipped required check would count as passed): set it back to draft and ready again, or give a label again; a pull request opened ready runs nothing until labelled. A newer run cancels the `public-text.yml` run before it; an edit
that changed neither the title nor the body runs nothing and cancels nothing. A newer `long-runs.yml`
run on a ref cancels the one before it, never a drain's, main's or a tag's, and so does
`flake-hunt.yml`'s; a run of `release.yml` waits for the one before it and cancels
nothing, and a repo test holds every workflow to a concurrency block that never cancels on main or a tag. A newer `test.yml` run on a drain cancels
the one before it, so any label added to a running drain, or a push to one labelled `ci:full`, starts it again; every other
pull request labelled `ci:full` has a group of its own too, so a push or a label cancels its older run, and two of them run side by side. The release workflow is one job, `release`, a call of birdtable/ci's `go-release.yml` at a full commit
sha (its page, `docs/go-release.md` there, says what each of its jobs does), with no steps of its own;
the call's `publish` is its one job whose token writes; it runs no go test (`os` is skipped). The call's guard refuses,
naming the reason, a tag that is not `vX.Y.Z` or `vX.Y.Z-rc.N`, a lightweight tag, and a version with no
`.changes/<version>.md` or that is not the latest `.changes` holds. verdict holds the tag's commit to main
and refuses a tag whose tree has no green drain proof (`test.yml`'s `proved-tree-<tree>` artifact). engine
builds `skein-database`, with cgo, on each system's own hosted runner (`task release-engine`: Linux on ubuntu
for each arch, fully static; both darwin targets on macOS 15), twice, a pass for build and one for
rebuild. Then build has
GoReleaser, at the pinned version, build skein, `skein-engine` and `skein-hook`, join each target's `skein-database`, and make the four archives, the four Linux packages and
`checksums.txt` and publish nothing (`task release-pack` then makes each macOS archive an app with skein's names, icon and ad hoc code seal, and `task release-carries` holds each to carrying all four, the `.rpm` all but `skein-hook`, and the names): its before hook, `task run IDS=licences`, stops on a module whose licence is off the
list and writes `THIRD_PARTY_NOTICES`, which every archive carries beside LICENSE and NOTICE, and
`hatch release check` holds each archive and package to `checksums.txt` and runs the Linux archive's `skein
version`. rebuild builds the tag again (`-trimpath` and the commit's time
make the bytes the same), install runs the Linux and macOS archives each on its own system in a
fresh home, and only when the two builds' `checksums.txt` are the same does check hand back build's
archives and packages and the notes, `.changes/<version>.md` word for word without its heading, as one
artifact. publish checks out and builds nothing: it holds the tag to the commit verdict proved and
each asset to `checksums.txt`, and `gh release create` publishes them. Its only credential is the
workflow's own `GITHUB_TOKEN`, `contents: write` granted on the call and taken by publish alone, with `id-token: write` and `attestations: write` for the signing job it is to have: every module and tool the call fetches
is public, hatch among them, and the run fails by name when hatch can't be fetched. The token is CI's,
and the binary holds none (R6). birdtable/ci is called at main in every workflow, so a fix there reaches the next run, and an outside action is pinned to a full commit sha. The Mac keeps `task verify`. `task release-snapshot` is a dry build into
`dist/`. A real tag's release is public and a test tag's, `vX.Y.Z-ci-test`, which goes through every
step, is only a draft, which a person deletes: that is the control for a change to the workflow, and the gate after a switch (`tag.yml` makes it as it makes the real tag).
Publish then asks GitHub for the release it made, with nine assets.

**The release drain.** The changelog batch
rides the release's last drain as its final commit: `task release` on a `drain-*` branch batches
and stops, and nothing merges onto the drain after it. The drain lands on main with its tree, so
the drain's hosted proof is the tag's tree, which the release's `verdict` job finds. docs/releasing.md says each step.

## Where things are decided

- `docs/register/` holds every bug and gap with an id that never changes, one file per row
  (`<id>.md`; its README says the shape, and `task register` prints the table). Nothing
  found is allowed to live only in a chat log.
- `internal/README.md` says where the code lives.

## Rules

**R1. Nothing changes except through the apply path, which records each action before it acts.**
--dry-run shows any command's effect and writes nothing. A person's verb is the consent; an
agent's or a learner's change needs the approval its level names.

**R2. Every agent comes from the roster**, as a named agent or as an instance of a declared
kind, and skein never starts anything else. A session skein did not start is listed and
left alone.

**R3. An agent stops only after it stands down, and after every stop hook says nothing is
unsaved.** A stop with no stop hook says so every time (`unsaved: not checked, no stop hook`),
and `skein fleet init`'s git template installs the git stop hook. Never killed. A refused stop says
what is unsaved.
Closing a settled, clean, pushed session through its launcher is a stop; a kill is ending a
session before a verified clean stand-down.
A pause is neither: `skein agent pause` closes a session idle at its
prompt, never mid turn, with no stand-down, and keeps its worktree as it is and its
conversation, which the agent's next start resumes. Nothing it holds is touched, so nothing
is lost, and R3's stop hooks are a stand-down's, not a pause's.

**R4. Every start checks the cap, the team's share, a kind's max, the phase, the machine
cap, memory, the disk and the account, then no live holder of the session it resumes, then no failed
setup step in its worktree**, in that order, with `review_cap` counted under the cap where it is set. A check that can't be read refuses the start and says what it
couldn't read, and while claude's session list can't be read nothing starts. A resume into a session another live process holds is queued, naming the pid, and with no bound pid every holder is another's once the agent is dead or stopped; only the session's own unreadable records, or a holder whose liveness is unread, refuse a resume. The check is made again as the start launches, from the session records and the machine's `claude` command lines: a start that waited behind the fleet's turn in the fleet's loop launches nothing while the agent's session or its name is live in any process, skein's or not, and is held. The fleet's room is read again there too, from the launcher's list: a start the cap, the team's share or its kind's max no longer fits launches nothing and is queued, saying so, whatever world its plan was made from (a send plans from the Engine's kept state). The machine cap and memory are read again there too, under the machine's turn (`<state>/_machine/room.lock`, waited for 30 s, else the start is queued as unread), which one start holds at a time across every fleet for its count and its claim, its row in the machine's room, and lets go before it launches: the claim holds the start's place until its session is listed and its memory for 2 minutes; a start that no longer fits is queued on that guard. A start is queued, until the first reset, only when every account the switcher could move it to is at or above the reserve (`[guards] account_reserve`, 95%), in either window; cswap's own switch line decides when to move to another account and is not where starts stop, so while any account is below the reserve a start goes ahead. Disk: below the floor (`[disk] available` in machine.toml, 20G when unset, 0 turns it off), read as free space on the state volume, a start is queued with `disk below floor`; an unreadable disk refuses it. Migration: `[guards] account_threshold` is gone (v0.1.3) and machine.toml that still sets it is refused with the name of its replacement; delete it and set `account_reserve` if 95 is not what you want. A person may lift the limit's hold for one command with `--past-limit` on `skein agent start`, `skein agent run` or `skein fleet start` (`skein fleet start`'s first round only): a full account passes, the ledger's start line carries `past_limit`, and an unread reading, the other eight checks and an agent (refused, exit 5) are not lifted.

**R5. Status is the runtime's own.** Busy, idle or waiting is what Claude Code reports
about itself: its hook events first, `claude agents --json` when the hooks are silent, its
session records when neither can be read, whichever launcher started the session; a record idle since the last hook event outranks events that still read working. Whether the process is alive is read from
the process table. A session whose reports can't be read is unknown, never idle, and what
could not be read is unread, never 0. Today `skein agent` and the TUI read the hook events
first, from skein-engine's rows alone, the fleet owned by the Engine or not; then the list,
then the records, then the ledger for an agent no live record speaks for,
and name the source. A session with an event that has no row yet has none of its
rows read, and an agent none from before such an event of a session. With an Engine that does not answer,
the plan says the hook events were not read, and so does `skein agent` while an agent runs, is queued, fell or
is unknown; with none, `skein agent` says in one line how the Engine last stopped, and nothing where it never ran.

**R6. Never root.** Logins are a person's job. skein holds no credential and signs nobody in:
a clone uses the login already on the machine, never prompts, and with none fails by name. The one thing skein writes in a runtime's own file is a folder's trust: before a start,
in the config home it starts in, the folder it starts in (its worktree, an instance's folder, a
dir the roster names) and the folders it adds (add_dirs, its scratch) are marked trusted, one key
a folder (Claude's `projects["<folder>"].hasTrustDialogAccepted`), every other byte kept and the
plan saying so first, so no trust dialog waits on a person. Never a credential,
a login or an account. `trust_folders = false` in skein.toml turns it off, and the dialog is a
person's again. A second write, off unless a person sets it: `[accounts] approve_moves = true` in
machine.toml has a start approve, in the same file, the moves between the accounts the home has
known (Claude's `approvedAccountMoves["login:<account>:<org>>login:<account>:<org>"]`, read from its
`knownAccounts`), the dialog's "Continue, and don't ask again" given in advance, which consents to
sharing a session's history across those accounts. It is the machine's, not a fleet's, and
`trust_folders` does not touch it. A failed approval is said and never refuses a start; off, the plan
says the account dialog may appear.

**R7. The engine names no project.** Project names, people, machines and repos live in a
project's own config. A repo test fails if the engine or its templates name one. It keeps a
floor of words as digests, which hides nothing, and checks each line again with its
separators taken out, so a name split by a hyphen or a dot is still one word.
`SKEIN_R7_ROSTER=<a real skein.toml>` adds that roster's names, and fails if the file can't
be read.

**R8. Launchers and runtimes each go through one interface.** A launcher hosts a process
and a runtime says what the process is. Nothing else calls tmux, Superset or
`claude`, and nothing but a runtime names an agent's program or its flags. `gate/runs.txt`
says, program by program, which package starts each, and `hatch runs` (`TestHatchRunsHoldsTheTreeToGateRuns`, in make
check's tests) holds the tree to it, with the sites where it cannot see the program named; depguard's `os-exec` row holds `os/exec` to the packages it names. Today they are
`internal/adapters/launcher/tmux`, `internal/adapters/launcher/superset` and `internal/adapters/launcher/orca` (each its own program, and tmux a heavy job's host),
`internal/adapters/runtime/claude`, `internal/adapters/proc` (the process table and its command lines, through go-proc), `internal/adapters/gitread` (a worktree's
`git status` and what no remote holds, read-only, for R3 and status, and a main clone's
bounded fetch of its remote-tracking refs and `git show` of the default branch, for the
phase and the run logs), `internal/adapters/git`, the one write: `git clone` of a repo's
main clone, `git worktree add` of an agent's folder under the fleet's agents folder, and
the copy of the ignored files `.worktreeinclude` names into it, and `git merge --ff-only` of the roster's own clone to its origin's default branch,
only when it is behind and nothing of its own, ignored files too, is where the commits write, never while another git holds its index.lock, which it
never removes, never when its own config names a program a checkout would run, each one
logged with the commits it applied, and `git worktree remove`, never forced, of
an agent's folder skein added under the agents folder, on `skein agent remove` once the
agent stood down and the folder reads clean and pushed; git's own check refuses a tree with
a changed or untracked file, and no other folder is removed (R3),
one `git commit`, of the files New fleet in the app wrote (skein.toml, a copied setup's kinds, and the run log where setup made its folder), only on a
person's key there, never by a command, a flag or an agent (`SKEIN_AGENT` set): by path in an index of its own, with the person's name,
signing and hooks, never a push, and refused, with the lines to type, where something else is staged, off the repo's main branch,
in a merge or a rebase, or over a file that was the person's,
`git config --local core.bare false` of a fleet clone with a work tree that a repo's own hook or test wrote bare, a round's step, never while another git holds its config.lock, which it never removes,
`internal/adapters/forge/github` (`gh`, spec.Forge: a ticket's state and a repo's default branch, read only, and one write:
a NOW line's day log, a file in the run log's folder alone, sent whole to the default branch over the version
it read and never forced, for `skein log now` as the fleet's loop runs it; a path outside that folder is
refused before gh runs, since an API write passes no hook),
`internal/adapters/forge/github/shim` (an agent's own `gh`, run as the agent asked once skein counted the call, spec.ForgeCLI),
`internal/adapters/hatch` (`hatch hook arm` and `hatch hook armed`, spec.HookArmer: a main clone's hooks armed
from origin's default branch, never a package install), and
`internal/tooling/clitest`, the test helper
that builds and runs skein itself and never reaches the binary. depguard's rows in `.golangci.yml`
hold the wider rule this one is part of: each import by its layer, a package taking its layer's row
by its path, and the imports against the grain in the layer baseline, warning as the line is typed.

**R9. Every guard says how it fails.** A session skein started puts its hook events to
skein-engine. A slow Engine is not a down one: with no answer inside the entry's time limit,
an Engine that speaks another release's door included, the plain tool-call entry answers
alone from local files and lets the call through where a guard needs the Engine's counts,
keeping its lines, each marked answered alone with why, for the Engine to take in. (Where
`[engine] http_hook` has a session ask over http, the Engine's port gives that answer itself
where the Engine is slow over it; with no Engine at the port no program is there to answer
alone, and every tool call is refused.) Only the
entries that need the Engine refuse then, a named list in code (`needsTheEngine`: the closed
guards, gate and ask), saying what failed with its reason token, and any other event passes,
a turn's end kept unsent too, one file a session, written over, so a turn that ends while the Engine is swapped does not read as
working.
A tool a closed guard holds (the shell tools, AskUserQuestion) runs that guard's entry alone,
which records the step and asks the plain entry's guards first, so each tool call is asked once.
An Engine that is down refuses every tool call, saying skein is not up and `skein engine
start`; so do a fleet with no database and a tool call that can't be read. One restarting,
its lock held while its socket takes no call or a planned restart's mark fresh (two minutes at
most), is waited for up to 10 s, by every `skein` command that acts too, and a tool call it
does not answer then is refused as restarting (`engine_restarting`), not as down. Nothing is
started. An answer ready too near that limit is not given, and its record never says allow,
and `skein doctor` counts the last hour's tool calls answered alone and refused for want of
an answer. The engine
answers for any fleet that has a database or is set up on this machine, handed over or not; for
one with neither a tool call is refused, naming `skein fleet init`. The hook decides nothing
it put to the engine. In what the hook answers itself (a session start, a watched file's change
and the wait at a stop) and what the engine runs, a hook that only records fails open: it exits 0
within its budget, whatever went wrong. The push and deploy gate fails closed, through the
runtime's own switch, so a gate that can't run refuses. A Bash or Monitor line that can't be
read is refused before any guard is asked. Every other guard fails open and
records what it could not read.

**R10. Claude first.** What the runtime already does, skein calls. skein builds only what
the runtime doesn't do. A built-in that does part of the job is wrapped,
never rebuilt.

**Messages between sessions.** Claude holds a cross-session message
whose sender and receiver are in different permission-mode classes (bypassing:
`bypassPermissions`; prompting: `default`, `acceptEdits`, `auto`, `dontAsk`) until a person
approves it, unless the receiver's `crossSessionInbound` says otherwise. A team under a hub
in another class sets `cross_session_inbound = "accept"`, which skein writes into each
agent's `--settings`; `skein fleet start -n` and `doctor` warn when it is missing. docs/configuration.md, "Sessions in
different permission modes".

**bypassPermissions is a fleet's mode.** `permission_mode = "bypassPermissions"`: `skein fleet check` takes it, the launch
passes it, and `skein fleet start -n` and `doctor` say which agents run in it. Allow rules are no-ops there;
deny rules and skein's `PreToolUse` guards still hold. docs/configuration.md, "Permissions".

## Words

**Comments: see [docs/agents/code-commenting.md](./docs/agents/code-commenting.md).**
**Words: see [docs/agents/tone.md](./docs/agents/tone.md).** Docs can be
funny. The CLI can't.

## Repo orientation

    cmd/skein/             main
    cmd/internal/wire/     the adapters handed to the commands and to a fleet's loop, a file each
    cmd/skein-hook/        the small hook program: reads the session's environment and the event,
                           asks skein-engine and writes its answer out; waits at a stop on one
                           read the Engine holds, and has skein look when it is answered; anything
                           else, and an ask the Engine did not answer, it hands to skein beside it
                           (app/hookask)
    cmd/skein-engine/      a second program, one per user by its lock (engine.lock in skein's
                           state folder): has skein-database run, the one beside it,
                           ending one of another release or folder, starting it
                           where none answers and again where one ended, and opens
                           no database itself, listens on a
                           socket in skein's sockets folder (the run folder, else its own
                           temp folder for skein), to this account alone, records the
                           socket's path in the state folder's engine/socket, where every
                           client reads it, answers "are you up" with the
                           door's number, owns and lets go the fleets it is told to, each
                           with one queue of its writes to skein-database and a loop
                           of its own in this process, kept in the
                           machine's database so a restart owns them again, and says which,
                           stops on a signal, or by itself once nothing has needed it for
                           [engine] rest_after with no login unit installed, every loop
                           ended and every write confirmed or counted
    cmd/skein-database/    the databases' own program, one per user by its lock (database.lock),
                           on a local socket, no port: opens the machine's database and a
                           fleet's as it is asked, names one that won't open and serves the
                           rest, and ends 5 minutes after its last connection closed. A
                           person's command or the Engine starts it, never an agent's; it
                           never calls nor starts the Engine, and takes writes from
                           the installed skein-engine that holds the engine lock alone
    internal/engine/host/  skein-engine's process (process/) and its socket (door/)
    internal/database/process/  skein-database's life: its lock, its socket, its databases, its rest
    internal/surfaces/cli/root/  the command tree, on cobra, run by go-console's Execute
    internal/cli/cmd/      one file per command, each returning an exit code; console.go is
                           the go-console session every command prints through
    internal/surfaces/cli/ui/  skein's style layer: its theme, words, error page and closing words,
                           drawn by go-console
    internal/domain/state/ the eleven states, derived from what the runtime read, read only
    internal/facts/registry/  the fleets on the machine: a name and a file each
    internal/domain/guard/ R4's checks on a start: the cap, the share, a
                           kind's max, the phase, the machine cap, memory, the disk, the account
    internal/domain/words/ a missing access as one finding text, for doctor and the plan
    internal/plan/         the reconcile: the plan, Apply, the rounds and run --wait
    internal/standdown/    request, its delivery once per nonce, and R3's words
    internal/jobs/         the machine's heavy-job slots: flock per slot, waiters in turn
    internal/database/store/  the Store port on DuckDB (cgo), with the extensions' download and
                           autoload off; the only importer of database/sql;
                           one database per fleet and a small one for the machine. Opened
                           through OpenWriter, its one writer, which commits the writes
                           waiting at once in one transaction (TestTheRecordHasOneWriter)
    internal/database/queries/  each shared question of those databases, by name, with what
                           its answer covers; reads alone, no transport
    internal/database/upkeep/  the care of those databases: backup, restore, export, the
                           standing backup, the sweep of old rows, the size limit, the
                           compaction and their sizes; it imports the store and nothing
                           of the Engine
    internal/kernel/fact/  the facts a reader hands on and the file they came from (FileID):
                           an L0 leaf the parser imports
    internal/hook/         skein hook claude <event>: the record, the binding, the brief, the
                           closed gate and ask guards, the rate guard, and the plugin
    internal/domain/brief/ the SessionStart brief, rendered under Claude's cap
    internal/domain/gate/  the gate's matcher: a Bash line read as a shell reads it
    internal/domain/phase/ the phase file's rules and what [states.X] allows; app/observe's Phase
                           reads the file off the remote, facts/phasecache keeps the last read
    internal/talk/         whether the operator has focused on an agent: the latest /skein:focus
                           or /skein:unfocus in the hook events, [talk] window the default length, and
                           whether held notes wait for it
    internal/facts/        L2, the stores of what happened, each read and written in
                           one place: ledger/, every action taken or refused, with
                           its reason; event/, an event's shape, redacted and capped, and
                           its sending to skein-engine, which keeps it; no file holds one;
                           unsent/,
                           a file per event whose send failed or was skipped, which
                           skein-engine takes in, its large data as content, and which
                           keeps its session's rows from being read until then;
                           inbox/, notes to an agent, kept by skein-engine in its fleet's
                           inbox table and delivered by its FileChanged hook, which watches
                           the agent's wake file; runlog/, the run logs on the default
                           branch, NOW lines and E2E verdicts, read through a spec.Git,
                           and a NOW line appended through the forge's one write;
                           agentdir/, the agents' folders in skein's state: listed, weighed,
                           removed; selfprofile/, the Engine's profile of itself, asked for and
                           answered by files in its folder;
                           refused/, the writes skein-database refused, for doctor and status
    internal/watch/        waiting and stalled agents, told to the lead, and to the operator where
                           [notify] routes it, once each as the fleet's notice rows remember; it
                           reads no CI run (B-722)
    internal/adapters/notify/  the operator channel: ntfy on the tailnet, and a fake
    internal/report/       the morning report
    internal/kernel/       L0, which imports nothing of skein's outside it:
                           paths, skein's own folders and binding files; spec, what crosses
                           the layers (Tri, Command, Git); clock, time as a value; seam, the
                           registry every extension point uses (docs/extending.md); redact,
                           go-run's redact/shape and skein's own rules, for every caller; logx,
                           structured logs, redacted; nearest, the one "Did you mean" for a
                           key in a config file; folder, a folder's entries, a missing one told
                           from an unread one, and the databases a state folder holds; reasons, the closed list of reason codes with their words,
                           and the contract-mismatch sentence; programs, skein's own programs: their
                           typed and shown names, and how one finds another; names, every command's name, in one
                           place: a rename is one line; workspace, the folder a start asks
                           a launcher or git for; access, one reading of an access a
                           roster needs; forgelimit, until when the forge's shared limit is
                           used up; layout, the words for how a Superset
                           workspace is laid out, shared by skein.toml's check and the
                           launcher; commitstream, a program's commits as one stream,
                           skein-database's and the Engine's to its clients
    internal/adapters/     L1: runtime/claude/,
                           runtime #1 (R8): exec.go is the one place claude runs, and only
                           to read; runtime/claude/read/, Claude's session records,
                           read only; git/, the one git
                           write: a main clone, an agent's worktree, its ignored files,
                           held to clone, worktree add and an unforced worktree remove;
                           machine/, the
                           OS reader: memory, swap, pressure, cores and boot; proc/,
                           the process table, spec.Processes: is a pid the process that
                           wrote a record, its tree; account/, cswap's usage and
                           accounts, read only, never a credential (R6), and every Claude
                           config home on the machine, by label
    internal/adapters/databaseclient/  L1: a client of skein-database, and Starter, the one way
                           to it: starts it where none runs, waits where one ends, and ends
                           one that hangs, once shown to be the process its lock names
    internal/app/          L4: observe/, the one
                           gathering of what runs and its one Derive, for status, the plan
                           and the TUI; its sources are handed in, never imported;
                           lifecycle/, a start's folder, used, made or refused;
                           logins/, a roster's accesses as findings, A-1 and A-2;
                           prune/, which of the agents' folders may go and why: old scratch,
                           orphans, never unsaved work nor a live agent's;
                           projectscope/, those fleets with their rosters open, and which
                           one a command means;
                           rostertree/, a project's config files off the disk, once each, into
                           the one tree domain/roster resolves an agent's settings from
    internal/adapters/gitread/  a worktree's git status, read-only (R3, status)
    internal/machine/      where machine.toml is, and the OS reader's names, forwarded
    kernel/spec's Launcher the one interface to tmux and Superset (R8); each runs in
                           adapters/launcher/tmux, superset and orca, a fake in fake/, and
                           tmux's job.go hosts a heavy job's command
    kernel/spec's Runtime  the one interface to an agent CLI; its runtime #1 is
                           adapters/runtime/claude, whose transcript/ reads
                           Claude's transcripts; the claude --bg
                           launcher is internal/adapters/launcher/claudebg
    internal/app/query/shape/     the reads' shapes, held by golden files
    internal/view/read/    what fills the shapes: records, transcripts, proc, git, cswap
    internal/tooling/      what only tests use, outside the layers:
                           screens/, the README's pictures, drawn from what the tests print;
                           clitest/, which builds the binary once and runs it; acceptance/,
                           the commands through the real binary; repo/, R7's guard over every
                           tracked file and the layers;
                           readtest/, view/read's made-up machine; register/, docs/register's rows, each
                           checked, and task register's table; fixtures/, acme and tidy, the
                           made-up fleets every config test reads
    docs/                  the register, agents/ for standards,
                           images/ for the README's pictures (task screens)
    hooks/                 pre-commit and pre-push, one hatch hook line each, running task's tiers
    Taskfile.yml           the gate's tiers and members, as go-task runs them
    gate/                  members.yaml, each tier's members; budgets.yaml, their limits; testtimes.txt, the tests' seconds new-tests deals its parts by
    internal/tooling/gate/ the gate's helper: a member's verdict, the summary, the selection's
                           policy, and the scripts' jobs in Go (the notices)
    scripts/               live-down, a program a person runs by hand;
                           every step of the gate and the release is a task

## Workflow

- Commits say what's true, not what was done, with a body that says why.
- Documentation lands in the same commit as the behaviour it describes.
- Never commit a secret, and never skip a failing test to get a green run.
- Examples and fixtures use made-up values: a fleet called `acme`, agents like `hub` and
  `builder-2`, a host called `box`, `example.com`.
