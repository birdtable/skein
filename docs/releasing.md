# Releasing skein

This page covers three things: how a release of skein is made, what one holds, and how to
check a download. AGENTS.md ("Releases") says who does each step and why.
`internal/tooling/repo/releasedocs_test.go` holds this page to the tree. Every task and
script it names must exist, and every asset it lists must be one the release builds. Each
`task` here is `go tool -modfile=tools/task.mod task`, the go-task the clone pins.

## How a release is made

1. **Every change carries a change file.** A change to the program adds a plain-words file
   under `.changes/unreleased` (`changie new`). A change that a person running skein would
   not notice adds a one-line reason in `.changes/none/<ticket>.md` instead. A repo test
   holds each branch to this.
2. **The release's last drain carries the batch.** `task release VERSION=vX.Y.Z` on the
   drain branch (`drain-<date>-<n>`) batches the change files into `.changes/<version>.md`,
   merges `CHANGELOG.md` from `.changes`, and stops so the entry can be read and committed.
   Without `VERSION` it takes changie's next patch. The batch is the drain's final commit:
   nothing merges onto the drain after it. The drain lands on main with its tree, so the
   drain's proof is the proof of the tag's tree and no second proof runs. So the release
   drain is proven by its pull request's hosted `test.yml` run (step 3). A batch made on main
   still works, but its tree is one no drain proved.

   **A fix that lands on the drain after the batch** adds no file under `.changes/unreleased`.
   Where a person running skein would notice it, it adds its line to `.changes/<version>.md`
   by hand, after the batch's last line, and runs `changie merge` so `CHANGELOG.md` matches;
   where nobody would, it adds `.changes/none/<ticket>.md`. The repo test that holds a branch
   to a change file takes either one in place of a change file. A change file that comes
   after the batch anyway is not lost: `task release VERSION=vX.Y.Z` run again on the drain
   merges it into the batch, after its last line, keeping the heading and the opening a
   person wrote, merges `CHANGELOG.md` again, removes the change file and stops, so that
   commit is the drain's last. Before the drain is proven, `.changes/unreleased` holds no
   change file: on the drain the release merges any it finds, and on main it refuses to tag
   while one waits, naming each, as the tag's notes would leave it out.

   **The notes name the Claude Code version the release was proven on.** Before the batch,
   the version the release drain's proof runs (`claude --version` on the machine that proves
   it) is the newest in the runtime's tested list (`Tested`, in
   `internal/adapters/runtime/claude/compat.go`), with its `claude agents --json` keys and
   types read into `testdata/compat`. The batch's opening then says it, as "Proven with
   Claude Code 2.1.340." A machine that runs another version is told so by `skein agent`
   in one line, and by `skein doctor`.

   **A release candidate**, `vX.Y.Z-rc.N`, is made the same way, with one difference: its
   batch keeps the change files (changie's `--keep`), so a candidate's entry with files
   waiting is its entry, and the tag goes ahead. The release's own batch, `task release
   VERSION=vX.Y.Z`, then takes every change file and removes the candidates' notes
   (`--remove-prereleases`), so vX.Y.Z's notes hold every change since the last release, and
   no candidate stays in `CHANGELOG.md`. The release workflow publishes a candidate as a
   GitHub pre-release, which GitHub never marks latest; its Linux packages are versioned
   `X.Y.Z~rc.N`, which apt and rpm sort below `X.Y.Z`. `module-live.yml` takes its
   tag as it takes a release's.

   `task release VERSION=vX.Y.Z` on a clean main, the branch or a detached HEAD at
   origin/main, once the drain has landed, is the local way to the tag. It does three things:
   - it runs the release's tiers, `task release-mac`;
   - it makes an annotated tag;
   - it stops.

   It builds nothing, publishes nothing and never pushes. The release task holds the steps.
   The workflow reads the tag and the tree's hosted proof, not who made the tag, so a person
   may make the annotated tag by hand (`git tag -a vX.Y.Z`) on the commit the drain landed.
3. **The tag's tree is proven by its drain's pull request.**
   - **Hosted proof:** on a `drain-*` pull request, `test.yml` runs `test` and `static`, and
     `proof` as well: vet and build for every system and the linked-TMPDIR run. `proved` then records the tree as the `proved-tree-<tree>` artifact,
     which the release's `verdict` job asks for. The drain lands on main with its tree, so the
     drain's run is the tag's proof. The pre-push hook reads it on a push that carries a `v*`
     tag (`skein proven --hosted`: the artifact, then GitHub's record of the run, a green
     `test.yml` run of a drain's pull request or the merge queue on a commit of that tree), after
     the run logs, and skips the full tier on a yes; a tree with no artifact, an expired one, or a
     forge it cannot read runs the full tier. A push to main or a branch never asks.
   - **Local proof:** `task proof-go` is a Linux box's proof of a tree, its line read by
     `skein proven <tree>`, and `task release` on main reads it (or `SKEIN_GO_PROVEN=<tree>`)
     to skip the Go tiers it names; `RELEASE=1` adds the long fuzz, and a release refuses a
     proof line that has no `fuzz-long=<s>`, naming it. The release workflow does not read it.
     Without a proof, `task release` runs the Go tiers itself; a proof of another tree refuses,
     naming both.

4. **`tag.yml` makes the tag on the commit the drain landed as.** A person starts it by hand,
   naming the tag and the full sha (`gh workflow run tag.yml --ref main -f tag=vX.Y.Z -f sha=<sha>`).
   It is a caller of birdtable/ci's `tag-push.yml`: the Taskfile's `release-tag` makes the annotated tag in a clone of the commit, under a token that reads, which `guard`'s
   `hatch tag --tagged` needs (a ref alone is a lightweight tag), and `tag-push.yml`'s push job, the one that writes, pushes it. It refuses a run not on main,
   a sha main does not hold, a tag that exists and a tag that is not `vX.Y.Z` or `vX.Y.Z-rc.N`
   (with `-ci-test` or without). It never moves a tag, reads no notes and no proof (the release's
   `guard` and `verdict` do), and a tag made with the workflow's token starts no workflow: not
   `test.yml`'s tag-push `verdict` and no build. No tag is pushed from a Mac.
5. **The release workflow builds and publishes it, on hosted runners.** A person starts
   `release.yml` by hand (`gh workflow run release.yml --ref <tag> -f tag=<tag>`, so the run is the tag's own).
   It has one job, `release`, a call
   of birdtable/ci's `go-release.yml` at main, with no steps of its own; it grants the
   call `contents: write`, which only the call's `publish` job takes, and `id-token: write` and
   `attestations: write` for the job that will sign a release, which the call does not have yet. The call's jobs
   (birdtable/ci `docs/go-release.md` says what each does and every setting) are, in order:
   - **guard:** refuses a tag that is not `vX.Y.Z` or `vX.Y.Z-rc.N` (a test tag adds `-ci-test`)
     or a lightweight tag, and a version with no `.changes/<version>.md`, with notes that are only
     a heading, or that is not the latest version `.changes` holds;
   - **verdict:** runs no test: the tag's tree was proved once, by its drain. It holds the tag's
     commit to main (validate-sha), asks for the `proved-tree-<tree>` artifact a green drain run
     of `test.yml` uploaded, and refuses without one. A proof line from the Mac does not stand for
     it, and nothing weakens it;
   - **engine:** `skein-database` is built with cgo, for DuckDB's library, on each system's own
     runner (`task release-engine`): Linux on ubuntu for each arch, fully static, and both darwin
     targets on macOS 15, asking for macOS 15.0 or later. Each target is built twice, once for
     build and once for rebuild, on hosted runners of their own. The Linux ones are linked in
     one image, `engine-image`, Ubuntu 24.04's by its digest: on arm64 the `libc.a` of Ubuntu 22.04
     and Debian 12 reaches only the first 4,096 entries of the program's table of addresses, and DuckDB
     needs more, so a static `skein-database` doesn't link there. Each drain links the arm64 one the same way
     (`task ci-engine-link`), and says how many entries its table holds;
   - **build:** GoReleaser builds `skein` and `skein-engine`, joins the engine jobs' `skein-database` for each target, and
     makes the archives, the Linux packages and `checksums.txt`, and publishes nothing. Its before hook, `task run
     IDS=licences`, stops on a module whose licence is off the list. `hatch release check`
     holds each archive and package to `checksums.txt`, and `task release-carries` holds each to
     carrying both and each Linux one to being static;
   - **rebuild:** the same build again, on a hosted runner of its own, with `skein-database`'s second pass. Each
     build takes the commit's time and no path of the runner (`-trimpath`, `mod_timestamp`, and
     every archive file's `mtime`, and `task release-times` before the packages, since the .rpm
     takes LICENSE's and `skein-database`'s time from disk), so two builds of a tag are the same byte
     for byte;
   - **install:** the Linux archive (`linux_amd64`) and the macOS one (`darwin_arm64`), each on
     its own system, unpacked into a home of its own, run version, init, check, a dry-run plan
     and the SessionStart hook (`TestTheReleaseArchiveRunsInAFreshHome`, its PASS by name);
   - **os:** skipped: the call names no system for it. go test on macOS, the system a drain's
     Linux proof leaves out, took 23 minutes of a release's 26. `long-runs.yml` runs it every night,
     on arm and on Intel, and holds no release: read the last night's before a tag;
   - **check:** only when the two builds' `checksums.txt` are the same, it hands back build's
     archives and packages, `checksums.txt` and the version's notes, `.changes/<version>.md`
     without its heading, as one artifact, with the commit it proved;
   - **publish:** the one job whose token writes, and only when every job before it is green. It
     checks out and builds nothing: it takes check's artifact, holds the tag to the commit verdict
     proved and each asset to `checksums.txt`, and `gh release create` publishes them with those
     notes. A real tag's release is public; a test tag's is a draft. It then asks GitHub for the
     release it made: named for the tag, a draft only for a test tag, and nine assets (the four
     archives, the four packages and `checksums.txt`).

   So before `gh release create` publishes, the tree must have its drain's proof, the two builds
   must be the same, the Linux archive's `skein version` must print the tag, and each system's
   archive must run in a home of its own.
6. **One more workflow, `module-live.yml`, a caller of birdtable/ci's `go-module-live.yml`**, runs on a
   pushed tag and by hand naming the published tag, once the repository is public (a tag the
   workflow made starts no workflow, so name it by hand):
   - on a clean ubuntu runner and a clean macOS runner, with no token and an empty home,
     `go install` fetches the tag through the proxy and the binary it builds reports that tag;
   - then the first fetch of the version through the public Go module proxy and its page on
     pkg.go.dev, which is what makes pkg.go.dev list it. The proxy and the checksum database keep
     what they first see of a version for good, so name only a tag meant to be public.

A **test tag**, `vX.Y.Z-ci-test`, goes through every job but `os` and is published only as a
draft. A person deletes the draft. This is the control for a change to the workflow, and the
gate after a switch: after a change to `release.yml`, to `tag.yml`, or to the sha of the call
`release.yml` takes, make `vX.Y.Z-ci-test` with `tag.yml` on the commit of a green drain, start
`release.yml` for it, and expect eight jobs green, `os` skipped and a draft, before the real tag is made.
`task release-snapshot` builds every release binary into `dist/` without a tag, and
publishes nothing.

## A candidate build, by hand

To try a build before it is a release, build the three programs from a clone, stamped with the
version you give them:

    task candidate VERSION=v0.4.1-rc.1

It builds `skein` and `skein-engine`, and `skein-database` with cgo, into `.tools/candidate`, and
runs each to say its version: `skein version`, `skein-engine --version` and `skein-database --version` all name
`v0.4.1-rc.1` and the commit. Without `VERSION` the stamp is what git describes, as a plain
`task build` gives. `INTO=<folder>` builds into another folder. It runs on any branch of a
fresh clone, with no tier and no slot but `skein job build` where the machine declares one,
and it installs nothing: copying the three programs where your shell finds them is your own
step.

## Long-run checks, by hand

`long-runs.yml` runs what a pull request and a drain leave out, every night on main and by hand
at any branch; on a night's run it reports on one standing issue and never holds anything.
Each long check has a place:

- **The long fuzz**, every fuzz target for a minute, runs every night in `long-runs.yml` through
  go-nightly (`fuzztime: 1m`). By hand it is `task run IDS=fuzz-long` (about 25 minutes of
  targets, a few at a time), or `task proof-go RELEASE=1` on a Linux box, whose proof line ends
  with its seconds, `fuzz-long=<s>`.
- **govulncheck and gitleaks over the whole history** are in every proof and every release.
- **The store's writer for five minutes**, one database over session after session, runs every
  night in `long-runs.yml`.
- **The race detector on every package** runs every night in `long-runs.yml` and in a Linux
  box's proof.

- **The budget run, on any ref:** `budget-run.yml`, started by hand (`workflow_dispatch` on the ref to
  measure: `scale` small or full, `compare-ref` main unless said) or by the label `ci:budget` on a pull
  request, runs the acceptance case of the Engine's budget (`SKEIN_BENCH=1`; full is
  `SKEIN_BUDGET_SCALE=1`, the epic's sizes) at the ref and at its base, side by side, through
  birdtable/ci's `ref-against-base.yml`. The tables, and their diff, are the job summary and one comment
  on the pull request, posted by ci's `sticky-comment.yml`; the fleet's databases are in actions/cache by
  size and by `internal/tooling/perf`'s files. Only its `comment` job writes, and it runs none of the ref.
- **The update from the release before** runs in every drain, on Linux, macOS and Windows (`task ci-update`).
  It replaces the programs of a running fleet in place, from the latest release to this tree, goes back
  with `skein engine stop --back-to`, and updates again; a first try with a broken skein-database is taken back with
  the programs kept beside the new ones. A session from before the update makes its tool calls all through, by the
  hook it started with. A hosted Windows runner is elevated, where every command of skein refuses (R6), so there
  the run holds less: the programs are replaced while skein-database runs, and the new one answers after the old
  is ended. A running fleet's update, and the way back, are not proven on Windows. By hand, on one system:
  `gh workflow run flake-hunt.yml -f test=TestAnUpdateFromTheReleaseBeforeKeepsTheFleet -f package=./internal/tooling/acceptance -f tags=update -f count=1 -f os=windows-latest`.
  Once a release is out, give it a row in `databaseLayouts`
  (`internal/kernel/spec/databaselayout.go`): without one there is no way back to it, and this test is red.
  The job's page shows what a person reads between the two programs.
- **One test, many times:** `flake-hunt.yml`, started by hand, runs one test on one system at one
  commit. The week's flaky tests and the long fuzz are birdtable/ci's go-flake-hunt and go-nightly.

`task machine` runs the checks for our own machines at once ([testing.md](./testing.md)).

Two more run by hand. e2e runs them, on the Linux machine, at any commit, and never while
it proves a tree; nothing runs them on a schedule. Each is a target, and each takes the
heavy-test slot where machine.toml declares one. A repo test fails when a command named here
is not a task of the Taskfile (`TestTheLongRunsAreTargets`).

- **A shuffled suite**, which finds a test that passes only after another: `task shuffle`.
  Run it before a release, and when a test passes alone and fails in its package. A red run
  prints its seed, and `task shuffle SEED=<seed>` runs that order again.
- **A flake hunt**, one test run until it fails:
  `task flake-hunt TEST=TestName PKG=./internal/<package>/`, 200 runs unless `COUNT` says.
  Run it when a test is red once and green on a retake, before the flake is called the
  machine's. `RACE=1` hunts a race.

## What a release holds

- An archive for each system: `skein_<version>_darwin_amd64.tar.gz`,
  `skein_<version>_darwin_arm64.tar.gz`, `skein_<version>_linux_amd64.tar.gz` and
  `skein_<version>_linux_arm64.tar.gz`. `<version>` is the tag without its `v`. Each archive
  holds the `skein` binary, `skein-engine`, `skein-database`, `README.md`,
  `CHANGELOG.md`, `LICENSE`, `NOTICE` and `THIRD_PARTY_NOTICES`. The last is the licence text of
  every module the three binaries link, and DuckDB's own licence files, for DuckDB's library and
  what it holds of other fleets (`tools/notices-duckdb.txt`).
- A macOS archive holds the three programs in `skein-app/Skein.app/Contents/MacOS`, as `Skein`,
  `Skein Engine` and `Skein Database`, the names the system shows for them, with the app's
  `Info.plist` and icon from `packaging/darwin`. `skein`, `skein-engine` and `skein-database` are
  links to them. `task release-carries` reads the names, the identifier, the icon and the links in each built archive.
  The app is laid out as a signed one is, so a signature adds its own files and moves none.
- `skein-database` is built with cgo, and on macOS it needs macOS 15.0 or later.
  On Linux every program is statically linked and needs no glibc or C++ library of a given version.
- A `.deb` and an `.rpm` for each Linux arch: `skein_<version>_linux_amd64.deb`,
  `skein_<version>_linux_arm64.deb`, `skein_<version>_linux_amd64.rpm` and
  `skein_<version>_linux_arm64.rpm`. Each holds `/usr/bin/skein`, `/usr/bin/skein-hook` (the
  same binary under the hook command's name), `/usr/bin/skein-engine`, `/usr/bin/skein-database` and the licence, and
  depends on no other package; no unit file or config:
  `skein fleet init` writes the user's unit, not root. The release check holds each to its line in
  `checksums.txt`; it does not unpack them.
- `checksums.txt`, the sha256 of each archive and package.
- The release notes: the version's change files, in plain words.

The binaries are not signed and not notarised. On macOS, a binary you download with a
browser may need its quarantine attribute cleared before it runs (`xattr -d
com.apple.quarantine skein`). A download fetched with `gh release download` or `curl`
carries no quarantine attribute.

## How to check a download

Compare the archive's sha256 against `checksums.txt` from the same release:

```bash
shasum -a 256 -c --ignore-missing checksums.txt   # sha256sum on Linux; must say OK
```

The README's install section shows the whole download, check and install.

## Putting the programs in place by a script

A script that updates a machine without the README's `tar` line puts these in one folder, `skein`
last, then a person runs `skein engine restart` there:

- **From a macOS archive:** `skein-app` whole, then the links `skein-database`, `skein-engine` and
  `skein`, as links (`cp -R` keeps them, plain `cp` does not). Take an earlier `skein-app` away
  first: `mv` does not replace a folder that holds files. A link whose `skein-app` is missing starts nothing.
- **Plain programs** (`task candidate`, a Linux archive): `skein-database`, `skein-engine`, `skein`.
  Copy each to a new name beside its place and `mv` it over. Never `cp` onto the name itself: on a
  Mac that name can be a link, and `cp` writes through it into the program that runs. They run from any folder; a
  Mac shows them by their file names.

Either way over the other works. The Engine that runs ends once its program is replaced, and its
login item starts the new one. `skein engine restart` writes the login item again where it names the
Engine by the other layout's path, and removes the one an early release wrote for `skein view`.
On the way back to v0.7, `skein engine stop --back-to` first gives the login item its plain path again.
