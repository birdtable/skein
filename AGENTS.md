# AGENTS.md

**skein** keeps a project's fleet of AI coding agents to the roster the project wrote
down: each agent declared once in `skein.toml`, started through a launcher (tmux or
Superset), briefed on who it is as it starts, and stopped when it goes idle with its work
pushed. Claude Code is the only runtime today.

**The CLI starts and stops a roster through tmux or Superset.** `plan`, `up` (and `--watch`),
`start`, `run`, `stop`, `park`, `send`, `release`, `setup`, `job` and `prune` are built, inside R4's guards; how
to add to them is [docs/extending.md](./docs/extending.md). tmux and Superset run, one
project can mix them (`launcher` in a kind's or an agent's file), `claude --bg` is a stub that runs nothing (it says what it would
run).

## Setup, build and test

- Go 1.27 (`go.mod` pins the toolchain). No other install: `go build ./...`.
- The owner's shared Go plumbing is public modules, one repo each: skein takes go-files' `write`,
  go-run's `version` and go-proc, so a public `go install` fetches nothing private.
- Every `task <name>` here is `go tool -modfile=tools/task.mod task <name>`: go-task, pinned in
  `tools/task.mod` and run from the clone, never installed. `task build` stamps the version.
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
    to main, of a `v*` tag, `SKEIN_PREPUSH=full` and `task verify` run them all. Then whether the clone is armed (`hatch hook armed`), R7's
    words in each pushed commit's message (`hatch names`), no merge no origin ref holds
    whose subject names an agent's `skein/` branch (`merge-subjects`: make it again with
    `git merge --no-ff -m "merge main"`), no `docs/register` row still
    holding the `PR_LINK` placeholder, the change file a moved parity golden or a raised
    limit owes, no test file making more bare temp folders than its row in `gate/tempdirs.txt`
    (`gate tempdirs`: a new test takes `isolate.TempDir(t)`, the folder with its links followed,
    docs/testing.md), no Go file built on some systems and not on others without its row in
    `gate/exemptions.yaml` (`gate osfiles`: `go list` for darwin, linux, freebsd and windows, cgo off, no
    compile and no test), secrets, gofmt and golangci-lint over the changed packages whole, against the preset's pinned revision as the full push lints (dupl compares a new file with its old siblings)
    (the shared lint preset, for linux and darwin, a finding is red; `task lint-counts`
    counts every line), with no `skein job` slot (a full push's lint takes a `lint` job's slots where machine.toml declares one, docs/testing.md, Slots), and
    actionlint over the workflows (`task actionlint`). Such a push reads its change against the
    nearest of origin/main and the origin drain branches, so a branch stacked on a drain checks its
    own commits and not the drain's, and golangci-lint keeps the account's one cache, so a fresh
    worktree does not lint cold. Its members take 10 s together (`tier-pre-push` in
    `gate/budgets.yaml`), and a push that takes longer says `OVER BUDGET` with the longest member,
    whatever the load; the line refuses nothing. A push to main or of a
    `v*` tag, or `SKEIN_PREPUSH=full`, reads against origin/main, lints every line, runs `go vet`
    and adds the members marked full (`go mod verify` among them), each of
    them in `task verify` too: `go test` of the packages the push reaches under a 60 s timeout, no
    race, the acceptance suite, arch.ports.24's OS-code scan (`os-code`), the help screen's test
    three times in one process (`task repeat`), each `tools/*.mod` tidy (`task tool-mods`), the build
    and vet for every system skein ships or keeps building (`task vet-cross`), the tests over every
    tracked file (R7, the register's rows), the golden files, govulncheck, the page's
    unit tests, type check, layers and format, the build, and the page's DOM tests (`task
    page-tests`: the page in one headless Chromium, reading a made-up machine and held to the
    design's checker as DOM assertions, no photographs). The packages are `task select`'s: what gta
    says the change reaches, read from the branch's fork point from main, so a merge of main adds
    none of main's, and the tests that name a changed file that is not Go. A Go build input
    (`go.mod`, `tools/`) reaches every package, and so do the gate's own files (`Taskfile.yml`,
    `gate/`, `hooks/`) and the release's and the secrets scan's config. That push takes the
    machine's `check` slot, unless a proof has covered its tree (`skein proven <tree>`, and on a push carrying a `v*` tag also `skein proven --hosted`, the drain's hosted proof of the tree), when every
    member skips. `task check` is the full push by hand, in the slot.
  - `task verify`, required before a merge: check's members, the race detector, the
    linked-TMPDIR run and the parity stamp, and, where the change reaches the page, the smoke set
    (twelve screens against their committed pictures in `docs/images`, the README's; on Linux
    against `docs/images/linux`, which holds a picture only where its difference from the Mac's is
    glyph edges, and a repo test fails when either set moves without the other) and the Chromium journeys. It also holds the hook's p99 under 300 ms
    (`task hook-p99`, not measured where the load is above the CPUs), send's and status's p50 over 31 agents under 200 ms, the world kept by the Engine's worker (`task kept-p50`, not measured there either), and `task hook-gate`: no C code in `cmd/skein`, its size and its best start. It runs every
    member whatever goes red, and takes the check and heavy-test slots once, for the whole run, so
    no member inside takes one again (`SKEIN_CHECK_HELD`, `SKEIN_HEAVY_HELD`). A change
    reaches the page when it touches `site/**`, `e2e/**`, `internal/view/**`,
    `docs/images/**`, the command tree that builds the view's server (`internal/cli/cmd/view*`,
    `internal/surfaces/cli/root/**`, `cmd/skein/**`), a package the view imports (`go list -deps
    ./internal/view/...`) or a path this list does not name; docs, skills and Go the view does not
    import reach none, and the page's members say they skipped. `SKEIN_VERIFY=all` and a release run
    them all.
  - `task release-mac`, the release tier: every member of every tier over every package, and every
    fuzz target for 10 seconds, gitleaks over the whole history, the release archive built as a
    snapshot and run in a home of its own, the full parity and the licences (Releases, below).
  - `task parity`, the full parity in Chromium and WebKit: when the design's reference, its
    checker, `palette.css` or the parity's sizes and themes (`e2e/parity/matrix.json`)
    change, and before a release (`task release-mac` runs it). A pass writes
    `site/test/reference/parity.stamp`, to commit; `task verify` fails while the reference, the
    checker, the palette or the matrix differs from it. **Parity has 0 differences
    before merge** of any design change. `task parity-quick` (two sizes, light) is for
    iterating, never enough to merge.
  - Every browser run takes 4 workers, a fixed width (`e2e/lib/workers.mjs`), `SKEIN_WORKERS` to set it, and prints the count with the load and memory it read. Where skein is installed and machine.toml declares the jobs, `task check`, the full
    push, `task verify` and `task release-mac` take the `check` slot (`slots = 2`), and verify,
    release-mac, parity, smoke and the journeys take `heavy-test`, each through `skein job` and
    once; elsewhere they simply run. The Go tools,
    go-task, golangci-lint, govulncheck, gitleaks, actionlint and hatch, are pinned each in its own `tools/<tool>.mod` and
    `.sum` and run as `go tool -modfile=tools/<tool>.mod <tool>`; the tiers build
    the pinned gitleaks, stamped, into the clone's `.tools/bin` and touch nothing outside it, copy hatch, gotestsum and golangci-lint there from the build cache, which other
    checkouts' builds write, and run those copies, and `task secrets-history` runs it by `hatch secrets` over HEAD's history and the
    tracked files, and GoReleaser is fetched there by hatch and checked by the sha256
    `tools.yaml` holds (`task goreleaser-bin`).
- `go test` runs under 4m (test, race) and 5m (accept). A loaded machine sets `SKEIN_TEST_TIMEOUT` and
  `SKEIN_ACCEPT_TIMEOUT` in its environment, never in a commit; the test members and the pre-push hook take them.
- The long runs by hand: the WebKit journeys (`task e2e`), a
  shuffled suite (`task shuffle`) and a flake hunt (`task flake-hunt`), each with when to run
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
- `task goldens` writes the view contract's golden files again: the shapes
  and every route's answer over the fixtures. `task goldens-check` is the gate: the same packages
  (`GOLDEN_PKGS`) compare with `SKEIN_GOLDEN` emptied and a `git diff --exit-code` over the golden
  folders fails naming a file that moved; it never writes.
- `task schema-ddl` writes the record schema's DDL, each dialect, into `schema/ddl/testdata`
  (`postgres.sql`, `duckdb.sql`, and `references.sql`, the query per relation that
  checks it where DuckDB holds no key), and `task goldens` runs it too. `goldens-check` compares them
  (`TestGolden`) and runs the generator's `-check`, which renders in memory, writes nothing and
  fails naming a stale file and its first differing line.
  `postgres-expected.sql` and `schema/record`'s column files stay the separate check of the
  columns.
- `task screens` draws the README's pictures again from what the commands print, and the
  view's from its page on `?demo=1` (`e2e/screens/shoot.mjs`); the tests and `task parity`
  fail while one is stale.
- `scripts/firstcall [BEFORE [AFTER]]` times the view's first call, one build against another,
  over a made-up fleet the shape of a live one (`internal/tooling/firstcall`, 840 MB), never the
  machine's. Its times are worth reading at a
  load under 3.
- The view's page is an Astro site in `site/`: `task
  build` builds it into the binary, `task site` type-checks it, `task layers` holds its
  boundaries (`site/scripts/check-layers.mjs`; 300 lines a file, no `any` and no raw `px` are ratchets
  against `site/scripts/layers-baseline.json`, which `--write` lowers and only `--grow` raises), `task format-web` its format, and `task page-unit`
  runs its tests; `task page-tests`, `task smoke` and `task parity` hold it (the tiers,
  above). `task e2e` runs every journey in both engines. Node is a build tool only.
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
  tiers, above). A branch push runs no test but the repo's own checks. arch.ports.24's OS-code scan over every Go
  file (`os-code`: a system's file name, a `//go:build` naming one, `runtime.GOOS`, a `/proc/`
  path or sysctl needs its row in `gate/exemptions.yaml`, and those rows only fall) run on
  the full push and in `task verify`.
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
`task release-mac` is one fan-out after one build, each step once and side by side, the full
parity first at the width read before any step starts: every gate, race, the linked-TMPDIR run, the parity stamp, the smoke set and the journeys. Where the Linux box
proved the tree's Go tiers (go, race, accept, lint, fuzz), as
`SKEIN_GO_PROVEN=<tree>` or a verdict `skein proven <tree>` reads,
the Mac runs `task release-mac GOPROVEN=1`: the members the proof doesn't name, the parity
stamp, the smoke set, the journeys and the full parity. A proof of another tree, or of this one with changes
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
nothing, labelled or not. A builder's pull request, draft or not, runs no `test.yml` job unless it carries the
label `ci:full`, given once to a change of `.github/`, packaging or OS-only code; each later push runs it again.
A drain's pull request once it is not a draft (and one labelled `ci:full`, a draft or not) runs `test.yml`'s `test` (go test,
then `gate/race.txt`'s packages under race, and the hook gate), `static` (gofmt, vet, lint, actionlint, the
modules, and vuln and licences when the modules change), and `proof` (vet and build for every system, the linked-TMPDIR run,
the page's tests in Chromium), and `proved` records its tree; a push to main runs only `cache`, which writes the caches
the next drain reads, and a `v*` tag runs only `verdict`, which finds that tree's green proof.
`gate/domains.txt` places every package in one domain, and the jobs are named for it: `go test engine`, `race cli fleet`,
`static facts`. `.github/scripts/changes.sh` says in its log what each job runs for, or that it is left out: a run that is
not of a whole tree runs the domains of the packages the change reaches (`task select`), vet and build only for OS code,
the page's tests only for the view, the surfaces or the page, the linked-TMPDIR run only for kernel, facts or adapters,
and everything when a file or package can't be placed.
A drain's proof is the whole tree with race, on Linux: `ci:full` carries `ci:race-all` (race on every reached package, a job a domain) with it, through the call's
`label-implies`; `ci:os` (go test of every package on macOS, in one job) is a label of its own, and either label alone gives its part to a pull request. macOS and race on every package (a job a domain) are also in
`long-runs.yml` every night, with the store's writer for five minutes, fuzz, the journeys in WebKit, vuln, licences, every commit's
secrets and the release dry run, which reports and never holds. The release workflow runs the same go test on macOS on arm at the tag, and publish waits for it; Intel is built and shipped, tested only by `long-runs.yml`. `flake-hunt.yml` runs
one test many times by hand; the week's flaky tests and the long fuzz are birdtable/ci's
go-flake-hunt and go-nightly. `public-text.yml` is the org's
check of what a pull request publishes, on every pull request, a draft too, since a draft's text
is public once pushed: when it is opened, reopened, labelled or marked ready, on an edit of its title or body, and on a
push only where `test.yml` runs on one (a pull request labelled `ci:full`); any other push is the push hook's to check,
and its skipped run cancels nothing. A pull request's `test.yml` run starts when it is labelled, marked ready or pushed to; opening
and reopening start nothing. A push runs jobs only on a pull request labelled `ci:full`, a draft or not; a push to any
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
the call's `publish` is its one job whose token writes; it tests again only macOS (`os`). The call's guard refuses,
naming the reason, a tag that is not `vX.Y.Z` or `vX.Y.Z-rc.N`, a lightweight tag, and a version with no
`.changes/<version>.md` or that is not the latest `.changes` holds. verdict holds the tag's commit to main
and refuses a tag whose tree has no green drain proof (`test.yml`'s `proved-tree-<tree>` artifact). engine
builds `skein-engine`, with cgo, on each system's own hosted runner (`task release-engine`: Linux on ubuntu
for each arch, fully static; both darwin targets on macOS 15), twice, a pass for build and one for
rebuild. Then build has
GoReleaser, at the pinned version, build skein, join the engine's four, and make the four archives, the four Linux packages and
`checksums.txt` and publish nothing (`task release-carries` holds each to carrying `skein-engine`): its before hook, `task run IDS=licences`, stops on a module whose licence is off the
list and writes `THIRD_PARTY_NOTICES`, which every archive carries beside LICENSE and NOTICE, and
`hatch release check` holds each archive and package to `checksums.txt` and runs the Linux archive's `skein
version`. rebuild builds the tag again (`-trimpath` and the commit's time
make the bytes the same), install runs the Linux and macOS archives each on its own system in a
fresh home, and only when the two builds' `checksums.txt` are the same does check hand back build's
archives and packages and the notes, `.changes/<version>.md` word for word without its heading, as one
artifact. publish checks out and builds nothing: it holds the tag to the commit verdict proved and
each asset to `checksums.txt`, and `gh release create` publishes them. Its only credential is the
workflow's own `GITHUB_TOKEN`, `contents: write` granted on the call and taken by publish alone: every module and tool the call fetches
is public, hatch among them, and the run fails by name when hatch can't be fetched. The token is CI's,
and the binary holds none (R6). The call and every action in it are pinned to a full commit sha. The Mac keeps what a runner cannot do: `task verify` and `task parity`
(the pictures). `task release-snapshot` is a dry build into
`dist/`. A real tag's release is public and a test tag's, `vX.Y.Z-ci-test`, which goes through every
step, is only a draft, which a person deletes: that is the control for a change to the workflow, and the gate after a switch (`tag.yml` makes it as it makes the real tag).
Publish then asks GitHub for the release it made, with nine assets.

**The release drain.** The changelog batch
rides the release's last drain as its final commit: `task release` on a `drain-*` branch batches
and stops, and nothing merges onto the drain after it. With the batch committed, `task release` there runs the
full parity beside the hosted proof, and on main skips it for the same tree. That parity never writes the stamp: a stale one stops it, and the stamp `task parity` writes then is a commit of its own, after the batch unless it was made before (docs/releasing.md, step 3). The drain lands on main with its tree, so
the drain's hosted proof is the tag's tree, which the release's `verdict` job finds. docs/releasing.md says each step.

## Where things are decided

- `docs/register/` holds every bug and gap with an id that never changes, one file per row
  (`<id>.md`; its README says the shape, and `task register` prints the table). Nothing
  found is allowed to live only in a chat log.
- `internal/README.md` says where the code lives.

## Rules

**R1. Nothing changes without --apply**, and the plan shows first. A reconcile that runs on
its own applies only what its last plan said, and logs each action with its reason. At a
terminal a dry run asks "Apply?" after its plan, and a yes is the --apply line it printed;
with no terminal, or `SKEIN_AGENT` set, nothing is asked.

**R2. Every agent comes from the roster**, as a named agent or as an instance of a declared
kind, and skein never starts anything else. A session skein did not start is listed and
left alone.

**R3. An agent stops only after it stands down.** Never with a dirty or unpushed tree, and
never killed. A refused stop says what is unsaved.
Closing a settled, clean, pushed session through its launcher is a stop; a kill is ending a
session before a verified clean stand-down.
A park is neither: `skein park` closes a session idle at its
prompt, never mid turn, with no stand-down, and keeps its worktree as it is and its
conversation, which the agent's next start resumes. Nothing it holds is touched, so nothing
is lost, and R3's clean and pushed is a stand-down's, not a park's.

**R4. Every start checks the cap, the team's share, a kind's max, the phase, the machine
cap, memory, the disk and the account, then no live holder of the session it resumes, then no failed
setup step in its worktree**, in that order, with `review_cap` counted under the cap where it is set. A check that can't be read refuses the start and says what it
couldn't read, and while claude's session list can't be read nothing starts. A resume into a session another live process holds is queued, naming the pid, and with no bound pid every holder is another's once the agent is dead or stopped; only the session's own unreadable records, or a holder whose liveness is unread, refuse a resume. The check is made again as the start launches, from the session records and the machine's `claude` command lines: a start that waited behind the fleet's turn in the Engine's worker or its parent launches nothing while the agent's session or its name is live in any process, skein's or not, and is held. A start is queued, until the first reset, only when every account the switcher could move it to is at or above the reserve (`[guards] account_reserve`, 95%), in either window; cswap's own switch line decides when to move to another account and is not where starts stop, so while any account is below the reserve a start goes ahead. Disk: below the floor (`[disk] available` in machine.toml, 20G when unset, 0 turns it off), read as free space on the state volume, a start is queued with `disk below floor`; an unreadable disk refuses it. Migration: `[guards] account_threshold` is gone (v0.1.3) and machine.toml that still sets it is refused with the name of its replacement; delete it and set `account_reserve` if 95 is not what you want. A person may lift the limit's hold for one command with `--past-limit` on `start`, `run` or `up` (`up`'s first round only): a full account passes, the ledger's start line carries `past_limit`, and an unread reading, the other eight checks and an agent (refused, exit 5) are not lifted.

**R5. Status is the runtime's own.** Busy, idle or waiting is what Claude Code reports
about itself: its hook events first, `claude agents --json` when the hooks are silent, its
session records when neither can be read, whichever launcher started the session. Whether the process is alive is read from
the process table. A session whose reports can't be read is unknown, never idle, and what
could not be read is unread, never 0. Today `status` and the view read the hook events
first, from skein-engine's rows alone, the fleet owned by the Engine or not; then the list,
then the records, then the ledger for an agent no live record speaks for,
and name the source; the view's past snapshot takes each state from the hook events alone,
the last one by then. A session with an event that has no row yet has none of its
rows read, and an agent none from before such an event of a session. With an Engine that does not answer,
`status`, the plan and the view say the hook events were not read.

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
sharing a session's history across those accounts. It is the machine's, not a project's, and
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
`internal/adapters/launcher/tmux` and `internal/adapters/launcher/superset` (each its own program, and tmux a heavy job's host),
`internal/adapters/runtime/claude`, `internal/adapters/proc` (the process table and its command lines, through go-proc), `internal/adapters/gitread` (a worktree's
`git status` and what no remote holds, read-only, for R3 and the view, and a main clone's
bounded fetch of its remote-tracking refs and `git show` of the default branch, for the
phase and the run logs), `internal/adapters/git`, the one write: `git clone` of a repo's
main clone, `git worktree add` of an agent's folder under the project's agents folder, and
the copy of the ignored files `.worktreeinclude` names into it, and `git merge --ff-only` of the roster's own clone to its origin's default branch,
only when it is clean and behind, never while another git holds its index.lock, which it
never removes, never when its own config names a program a checkout would run, each one
logged with the commits it applied, and `git worktree remove`, never forced, of
an agent's folder skein added under the agents folder, on `skein remove --apply` once the
agent stood down and the folder reads clean and pushed; git's own check refuses a tree with
a changed or untracked file, and no other folder is removed (R3),
`git config --local core.bare false` of a fleet clone with a work tree that a repo's own hook or test wrote bare, a round's step, never while another git holds its config.lock, which it never removes,
`internal/adapters/forge/github` (`gh`, spec.Forge: a ticket's state and a repo's default branch, read only, and one write:
a NOW line's day log, a file in the run log's folder alone, sent whole to the default branch over the version
it read and never forced, for `skein log now` as the Engine's worker runs it; a path outside that folder is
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
keeping its lines, each marked answered alone with why, for the Engine to take in. Only the
entries that need the Engine refuse then, a named list in code (`needsTheEngine`: the closed
guards, gate and ask), saying what failed with its reason token, and any other event passes.
An Engine that is down refuses every tool call, saying skein is not up and `skein engine
start`; so do a fleet with no database and a tool call that can't be read. Nothing is
started. An answer ready too near that limit is not given, and its record never says allow,
and `skein doctor` counts the last hour's tool calls answered alone and refused for want of
an answer. The engine
answers for any fleet that has a database or is set up on this machine, handed over or not; for
one with neither a tool call is refused, naming `skein setup --apply`. The hook decides nothing
it put to the engine. In what the hook answers itself (a session start, a watched file's change
and the wait at a stop) and what the engine runs, a hook that only records fails open: it exits 0
within its budget, whatever went wrong. The push and deploy gate fails closed, through the
runtime's own switch, so a gate that can't run refuses. Every other guard fails open and
records what it could not read.

**R10. Claude first.** What the runtime already does, skein calls. skein builds only what
the runtime doesn't do, and the view. A built-in that does part of the job is wrapped,
never rebuilt.

**Messages between sessions.** Claude holds a cross-session message
whose sender and receiver are in different permission-mode classes (bypassing:
`bypassPermissions`; prompting: `default`, `acceptEdits`, `auto`, `dontAsk`) until a person
approves it, unless the receiver's `crossSessionInbound` says otherwise. A team under a hub
in another class sets `cross_session_inbound = "accept"`, which skein writes into each
agent's `--settings`; `plan` and `doctor` warn when it is missing. docs/configuration.md, "Sessions in
different permission modes".

**bypassPermissions is a fleet's mode.** `permission_mode = "bypassPermissions"`: `check` takes it, the launch
passes it, and `plan` and `doctor` say which agents run in it. Allow rules are no-ops there;
deny rules and skein's `PreToolUse` guards still hold. docs/configuration.md, "Permissions".

## Words

**Comments: see [docs/agents/code-commenting.md](./docs/agents/code-commenting.md).**
**Words: see [docs/agents/tone.md](./docs/agents/tone.md).** Docs can be
funny. The CLI can't.

**The view's page: see [docs/agents/view-ui.md](./docs/agents/view-ui.md)** before adding to
`site/` or writing a view ticket: its parts, words, style, accessibility, size and gate, each
rule with an id and what holds it. A view PR names the rules it touched.

## Repo orientation

    cmd/skein/             main
    cmd/skein-engine/      a second program, one per user by its lock (engine.lock in skein's
                           state folder): opens the machine's database, listens on a
                           socket in skein's sockets folder (the run folder, else its own
                           temp folder for skein), to this account alone, records the
                           socket's path in the state folder's engine/socket, where every
                           client reads it, answers "are you up" with the
                           door's number, owns and lets go the fleets it is told to, each
                           with its database open through its one writer and a worker of
                           its own (the skein beside it, engine worker), kept in the
                           machine's database so a restart owns them again, and says which,
                           serves Skein Web, the page, through the same skein (engine
                           web, on view_addr), stops on a signal, every worker ended and
                           every database closed
    internal/engine/host/  skein-engine's process (process/) and its socket (door/)
    internal/surfaces/cli/root/  the command tree, on cobra, run by go-console's Execute
    internal/cli/cmd/      one file per command, each returning an exit code; console.go is
                           the go-console session every command prints through
    internal/surfaces/cli/ui/  skein's style layer: its theme, words, error page and closing words,
                           drawn by go-console
    internal/formation/    skein.toml: parse and check
    internal/config/       machine, project, kind and agent files into one effective config
    internal/domain/state/ the eleven states, derived from what the runtime read, read only
    internal/registry/     the projects on the machine, read only
    internal/domain/guard/ R4's checks on a start: the cap, the share, a
                           kind's max, the phase, the machine cap, memory, the disk, the account
    internal/domain/words/ a missing access as one finding text, for doctor and the plan
    internal/plan/         the reconcile: the plan, Apply, the watch and run --wait
    internal/standdown/    request, its delivery once per nonce, and R3's words
    internal/jobs/         the machine's heavy-job slots: flock per slot, waiters in turn
    internal/engine/store/ the Store port on DuckDB (cgo), with the extensions' download and
                           autoload off; the only importer of database/sql;
                           one database per fleet and a small one for the machine. Opened
                           through OpenWriter, its one writer, which commits the writes
                           waiting at once in one transaction (TestTheRecordHasOneWriter)
    internal/kernel/fact/  the facts a reader hands on and the file they came from (FileID):
                           an L0 leaf the parser imports
    internal/hook/         skein hook claude <event>: the record, the binding, the brief, the
                           closed gate and ask guards, the rate guard, and the plugin
    internal/domain/brief/ the SessionStart brief, rendered under Claude's cap
    internal/domain/gate/  the gate's matcher: a Bash line read as a shell reads it
    internal/phase/        the phase file on the remote, its cache, and what [states.X] allows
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
                           removed
    internal/watch/        waiting and stalled agents, told to the lead, and to the operator where
                           [notify] routes it, once each as the fleet's notice rows remember; it
                           reads no CI run (B-722)
    internal/notify/       the operator channel: ntfy on the tailnet, and a fake
    internal/report/       the morning report
    internal/kernel/       L0, which imports nothing of skein's outside it:
                           paths, skein's own folders and binding files; spec, what crosses
                           the layers (Tri, Command, Git); clock, time as a value; seam, the
                           registry every extension point uses (docs/extending.md); redact,
                           go-run's redact/shape and skein's own rules, for every caller; logx,
                           structured logs, redacted; nearest, the one "Did you mean" for a
                           key in a config file; reasons, the closed list of reason codes with their words,
                           and the contract-mismatch sentence; names, every command's name, in one
                           place: a rename is one line; workspace, the folder a start asks
                           a launcher or git for; access, one reading of an access a
                           roster needs; layout, the words for how a Superset
                           workspace is laid out, shared by skein.toml's check and the
                           launcher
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
    internal/app/          L4: observe/, the one
                           gathering of what runs and its one Derive, for status, the plan
                           and the view; its sources are handed in, never imported;
                           lifecycle/, a start's folder, used, made or refused;
                           logins/, a roster's accesses as findings, A-1 and A-2;
                           prune/, which of the agents' folders may go and why: old scratch,
                           orphans, never unsaved work nor a live agent's
    internal/adapters/gitread/  a worktree's git status, read-only (R3, the view)
    internal/machine/      machine.toml, and the OS reader's names, forwarded
    kernel/spec's Launcher the one interface to tmux and Superset (R8); each runs in
                           adapters/launcher/tmux and superset, a fake in fake/, and
                           tmux's job.go hosts a heavy job's command
    kernel/spec's Runtime  the one interface to an agent CLI; its runtime #1 is
                           adapters/runtime/claude, whose transcript/ reads
                           Claude's transcripts; the claude --bg
                           launcher is internal/adapters/launcher/claudebg
    internal/view/         the read-only view, loopback only
    internal/app/query/shape/     the view's data contract: its shapes, held by golden files
    internal/view/read/    what fills the contract: records, transcripts, proc, git, cswap
    internal/surfaces/view/web/  the page the binary carries, served under a strict policy
    site/                  the page: Astro, the reference it is held to (test/reference)
    e2e/                   the browser journeys, task parity's runner, the view's pictures
    internal/tooling/      what only tests use, outside the layers:
                           screens/, the README's pictures, drawn from what the tests print;
                           clitest/, which builds the binary once and runs it; acceptance/,
                           the commands through the real binary; repo/, R7's guard over every
                           tracked file and the layers;
                           readtest/, the view's made-up machine; register/, docs/register's rows, each
                           checked, and task register's table; fixtures/, acme and tidy, the
                           made-up projects every config test reads
    docs/                  the register, agents/ for standards,
                           images/ for the README's pictures (task screens)
    hooks/                 pre-commit and pre-push, one hatch hook line each, running task's tiers
    Taskfile.yml           the gate's tiers and members, as go-task runs them
    gate/                  members.yaml, each tier's members; budgets.yaml, their limits
    internal/tooling/gate/ the gate's helper: a member's verdict, the summary, the selection's
                           policy, and the scripts' jobs in Go (the parity stamp, the notices)
    scripts/               firstcall and live-down, the two programs a person runs by hand;
                           every step of the gate and the release is a task

## Workflow

- Commits say what's true, not what was done, with a body that says why.
- Documentation lands in the same commit as the behaviour it describes.
- Never commit a secret, and never skip a failing test to get a green run.
- Examples and fixtures use made-up values: a project called `acme`, agents like `hub` and
  `builder-2`, a host called `box`, `example.com`.
