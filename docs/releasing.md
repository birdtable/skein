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
   Claude Code 2.1.340." A machine that runs another version is told so by `skein status`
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
     `proof` as well: vet and build for every system, the linked-TMPDIR run and the page's
     tests in Chromium. `proved` then records the tree as the `proved-tree-<tree>` artifact,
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
   - **Browser tiers:** the Mac runs the parity stamp, the smoke set and the journeys, which the
     full parity, the longest step, starts first and alone as soon as the tree exists, at `RELEASE_PARITY_WORKERS` (4 unless set), and the release
     says its time; release-mac then leaves it out. On the release drain that carries
     the entry, `task release` runs it there, beside the Linux proof. A pass is noted for that
     tree under git's common dir (`skein-parity/<tree>`), and `task release` on main in the same
     clone does not run it again. The note is a convenience of that clone, not a proof line:
     `skein proven` does not read it, and without it the parity runs.

     That run never changes the parity stamp, so it never leaves the drain with a change to
     commit after the batch. It checks the stamp first (`parity-stamp`), and a pass with a stamp
     that already names the reference, the checker, the palette and the matrix leaves the stamp
     as it is. A stale stamp fails that check, so the release stops before the parity runs:
     run `task parity` on the drain, commit the stamp it writes, and run `task release` again.
     Commit the stamp before the batch where you can. A stamp committed after the batch is a
     second commit, so the batch is no longer the drain's last one. The drain is then proven at
     that commit instead, and the release's parity runs on that tree.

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
   of birdtable/ci's `go-release.yml` at a full commit sha, with no steps of its own; it grants the
   call `contents: write`, which only the call's `publish` job takes. The call's jobs
   (birdtable/ci `docs/go-release.md` says what each does and every setting) are, in order:
   - **guard:** refuses a tag that is not `vX.Y.Z` or `vX.Y.Z-rc.N` (a test tag adds `-ci-test`)
     or a lightweight tag, and a version with no `.changes/<version>.md`, with notes that are only
     a heading, or that is not the latest version `.changes` holds;
   - **verdict:** runs no test: the tag's tree was proved once, by its drain. It holds the tag's
     commit to main (validate-sha), asks for the `proved-tree-<tree>` artifact a green drain run
     of `test.yml` uploaded, and refuses without one. A proof line from the Mac does not stand for
     it, and nothing weakens it;
   - **engine:** `skein-engine` is built with cgo, for DuckDB's library, on each system's own
     runner (`task release-engine`): Linux on ubuntu for each arch, fully static, and both darwin
     targets on macOS 15, asking for macOS 15.0 or later. Each target is built twice, once for
     build and once for rebuild, on hosted runners of their own;
   - **build:** first `task release-page` builds the view's page with Node 24. GoReleaser then builds `skein`,
     joins the engine job's four `skein-engine`s, and makes the archives,
     the Linux packages and `checksums.txt`, handing the page to every build through go build's `-overlay` (
     v0.2.3's archives carried no page), and publishes nothing. Its before hook, `task run
     IDS=licences`, stops on a module whose licence is off the list. `hatch release check`
     holds each archive and package to `checksums.txt`, and `task release-carries` holds each to
     carrying `skein-engine` and each Linux one to being static;
   - **rebuild:** the same build again, on a hosted runner of its own, with the engine's second pass. Each
     build takes the commit's time and no path of the runner (`-trimpath`, `mod_timestamp`, and
     every archive file's `mtime`, and `task release-times` before the packages, since the .rpm
     takes LICENSE's and skein-engine's time from disk), so two builds of a tag are the same byte
     for byte;
   - **install:** the Linux archive (`linux_amd64`) and the macOS one (`darwin_arm64`), each on
     its own system, unpacked into a home of its own, run version, init, check, a dry-run plan
     and the SessionStart hook (`TestTheReleaseArchiveRunsInAFreshHome`, its PASS by name);
   - **os:** go test of every package on macOS on arm, on the tag's tree, the system a drain's
     Linux proof leaves out; one leg of up to 60 minutes, and a red one holds publish. Intel is built and
     shipped but not tested here; `long-runs.yml` tests it every night;
   - **check:** only when the two builds' `checksums.txt` are the same, it hands back build's
     archives and packages, `checksums.txt` and the version's notes, `.changes/<version>.md`
     without its heading, as one artifact, with the commit it proved;
   - **publish:** the one job whose token writes, and only when every job before it is green. It
     checks out and builds nothing: it takes check's artifact, holds the tag to the commit verdict
     proved and each asset to `checksums.txt`, and `gh release create` publishes them with those
     notes. A real tag's release is public; a test tag's is a draft. It then asks GitHub for the
     release it made: named for the tag, a draft only for a test tag, and nine assets (the four
     archives, the four packages and `checksums.txt`).

   So before `gh release create` publishes, the tree must have its drain's proof, go test must
   pass on macOS, the two builds must be the same, the Linux archive's `skein version` must print
   the tag, and each system's archive must run in a home of its own.
6. **One more workflow, `module-live.yml`, a caller of birdtable/ci's `go-module-live.yml`**, runs on a
   pushed tag and by hand naming the published tag, once the repository is public (a tag the
   workflow made starts no workflow, so name it by hand):
   - on a clean ubuntu runner and a clean macOS runner, with no token and an empty home,
     `go install` fetches the tag through the proxy and the binary it builds reports that tag;
   - then the first fetch of the version through the public Go module proxy and its page on
     pkg.go.dev, which is what makes pkg.go.dev list it. The proxy and the checksum database keep
     what they first see of a version for good, so name only a tag meant to be public.

A **test tag**, `vX.Y.Z-ci-test`, goes through all nine jobs and is published only as a
draft. A person deletes the draft. This is the control for a change to the workflow, and the
gate after a switch: after a change to `release.yml`, to `tag.yml`, or to the sha of the call
`release.yml` takes, make `vX.Y.Z-ci-test` with `tag.yml` on the commit of a green drain, start
`release.yml` for it, and expect nine jobs green and a draft, before the real tag is made.
`task release-snapshot` builds every release binary into `dist/` without a tag, and
publishes nothing.

## A candidate build, by hand

To try a build before it is a release, build both programs from a clone, stamped with the
version you give them:

    task candidate VERSION=v0.4.1-rc.1

It builds `skein`, with the page, and `skein-engine`, with cgo, into `.tools/candidate`, and
runs each to say its version: `skein version` and `skein-engine --version` both name
`v0.4.1-rc.1` and the commit. Without `VERSION` the stamp is what git describes, as a plain
`task build` gives. `INTO=<folder>` builds into another folder. It runs on any branch of a
fresh clone, with no tier and no slot but `skein job build` where the machine declares one,
and it installs nothing: copying the two programs where your shell finds them is your own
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

- **One test, many times:** `flake-hunt.yml`, started by hand, runs one test on one system at one
  commit. The week's flaky tests and the long fuzz are birdtable/ci's go-flake-hunt and go-nightly.

`task machine` runs the checks for our own machines at once ([testing.md](./testing.md)).

Three more run by hand. e2e runs them, on the Linux machine, at any commit, and never while
it proves a tree; nothing runs them on a schedule. Each is a target, and each takes the
heavy-test slot where machine.toml declares one. A repo test fails when a command named here
is not a task of the Taskfile (`TestTheLongRunsAreTargets`).

- **The journeys in WebKit and Chromium**: `task e2e`. Run it before a release, and after a
  change to the page or the journeys that the Chromium-only runs could pass in WebKit's place.
  A release's journeys are Chromium alone, so this is where WebKit runs.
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
  holds the `skein` binary, which carries the view's page, `skein-engine`, `README.md`,
  `CHANGELOG.md`, `LICENSE`, `NOTICE` and `THIRD_PARTY_NOTICES`. The last is the licence text of
  every module the two binaries link, and DuckDB's own licence files, for DuckDB's library and
  what it holds of other projects (`tools/notices-duckdb.txt`).
- `skein-engine` is built with cgo. On macOS it needs macOS 15.0 or later. On Linux it is
  statically linked and needs no glibc or C++ library of a given version.
- A `.deb` and an `.rpm` for each Linux arch: `skein_<version>_linux_amd64.deb`,
  `skein_<version>_linux_arm64.deb`, `skein_<version>_linux_amd64.rpm` and
  `skein_<version>_linux_arm64.rpm`. Each holds `/usr/bin/skein`, `/usr/bin/skein-hook` (the
  same binary under the hook command's name), `/usr/bin/skein-engine` and the licence, and
  depends on no other package; no unit file or config:
  `skein setup` writes the user's unit, not root. The release check holds each to its line in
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
