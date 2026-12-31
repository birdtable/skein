# The repo's settings on GitHub

What `birdtable/skein` is set to. GitHub holds these, not the tree, so this list is what the
repo is checked against, and anyone can read them back with the calls under each heading. The
workflows they name are in `.github/workflows`.

## The test cycle

Each test runs at the stage where it can find something:

| Stage | What runs | Where |
|---|---|---|
| Commit and push | static checks of seconds, never a test | the hooks, on the machine that pushes |
| A builder's head | the changed packages' tests (a named test in a heavy package) and lint of the changed folders, under `skein job` | the builder's machine |
| A builder's pull request, a draft or not | only `public-text`, when it is opened, reopened, labelled or marked ready, on an edit of its title or body, and on a push only when it is labelled `ci:full` (any other push is the push hook's to check); `test.yml` runs nothing unless the pull request is labelled `ci:full` (a change to `.github/`, packaging or OS-only code, given once; each later push runs it again), which runs the drain's jobs below; a push to one without the label leaves a run that skips every job | `public-text.yml` |
| A drain's pull request once it is not a draft (marking it ready starts the run; a push runs no job unless it carries `ci:full`, so after one set it back to draft and ready again, or give a label again; one opened ready runs nothing until labelled), or one labelled `ci:full`, a draft or not, which a push runs again | the `ci` job, a call of birdtable/ci's go-lib, which reads the change (`task select` from the head, `gate/domains.txt`, and the files every package is built through) and runs what it reaches, which for a drain is the whole tree: `go test` a job a domain of `gate/domains.txt`, the packages of `gate/race.txt` under race, static (gofmt, vet, and golangci-lint for linux and darwin through `task ci-lint`), vet and build for every system, and skein's own checks, each a task of the Taskfile: `ci-hook-gate`, `ci-page-tests` (the page's tests in Chromium), `ci-linked-tmp` `ci-licences` and `ci-update` (the update from the last release to this tree and back, on Linux and macOS, and the programs' replacement alone on Windows); `verdict` then reads them all and, on a drain or the merge queue whose whole tree is green, records the tree as `proved-tree-<tree>` | `test.yml`, ubuntu |
| A push to main | no test again: nothing runs, and the nightly writes the Go caches the next drain reads | `test.yml`, `long-runs.yml` |
| A `v*` tag | `tag` finds the green proof of that tree, and is red without one; the release workflow runs go test on macOS before it publishes | `test.yml` |
| The release, by hand at a tag | the guard; `verdict`, the tree's drain proof; `build` and `rebuild`, compared byte for byte; `install` on Linux and macOS; then `publish` | `release.yml` |
| Every night, and by hand | through birdtable/ci's go-nightly: go test on Linux and macOS (arm, and Intel report-only), race on every package, fuzz, vulnerabilities for linux, darwin and windows, each test three times shuffled (`count: 3`); skein's own checks as its tasks: the store's writer for five minutes, the journeys in WebKit and Chromium, licences, every commit's secrets; beside the call, the release dry run; it reports on one standing issue (birdtable/ci's nightly-report: a red night opens it, a green one closes it) and never holds | `long-runs.yml` |
| By hand | one test, many times, on one system at one commit | `flake-hunt.yml` |
| By hand | go test on Windows of each package `gate/windows.txt` lists, or of the packages the run names | `windows-tests.yml` |
| By hand, and on the label `ci:budget` | the Engine's budget run at a ref and at its base (small or full sizes), their tables as the job summary and a pull request comment | `budget-run.yml` |
| On a pull request's label | `ci:os` the macOS job (go test of every package) on a drain, or beside `ci:full` on a pull request that is not a drain's; `ci:race-all` every reached package under race, a job a domain, on a run that calls go-lib; `ci:full` on any pull request runs the drain's jobs and carries `ci:race-all` with it (the call's `label-implies`), so race on every reached package runs beside it, on Linux; macOS is `ci:os` alone | `test.yml` |

A newer `test.yml` run cancels a drain's running one, so any label added to a running drain, or a
push to one labelled `ci:full`, starts its proof again; a push to a drain without it has a group of
its own and cancels nothing. Every other pull request labelled `ci:full` has its own group,
`ci-full-<branch>`, so a push or a label cancels its older run, and two of them run side by side. Every label starts a run of both workflows, and GitHub cannot filter a label at the trigger. A job a label should not start would end skipped, and a skipped required check counts as passed, so a red head could merge: no job skips a label, and a second label while a proof runs restarts it. Give the labels that are not `ci:full` first and `ci:full` last, and mark a pull request ready before labelling it. `public-text.yml` reads an edit only when the title or body changed: a change of
base alone keeps the last result until the next run: a label, marking it ready, or a push to a
pull request labelled `ci:full`. A push to any other pull request skips the job in a group of its
own, so it cancels no real check.

## Merges

Squash merges only, so main's history is one commit for each pull request, and that commit's
message is the pull request's title and body, which `public-text.yml` has read.

| Setting | Value |
|---|---|
| `allow_squash_merge` | true |
| `allow_merge_commit` | false |
| `allow_rebase_merge` | false |
| `squash_merge_commit_title` | `PR_TITLE` |
| `squash_merge_commit_message` | `PR_BODY` |
| `delete_branch_on_merge` | true |
| `has_wiki` | false |

Read back: `gh api repos/birdtable/skein --jq '{allow_squash_merge, allow_merge_commit,
allow_rebase_merge, squash_merge_commit_title, squash_merge_commit_message,
delete_branch_on_merge, has_wiki}'`.

## Actions

On, with birdtable/ci called at main, every outside action pinned to a full commit sha, and a token that
reads and approves nothing. GitHub's own setting that requires a full sha (`sha_pinning_required`) is off,
since it refuses a call at main; `TestTheCIWorkflowsRunOnlyInPublicAndHoldNothing` holds the outside actions.
The workflows set `permissions: contents: read` themselves. Only the release's call (`actions: read`, for the tree-proof) also reads the runs
and artifacts, the nightly's `report` writes issues and, through nightly-report's keeper, re-enables the schedule. The
release sets `contents: write` for its own run alone, and `id-token: write` and `attestations: write`, which its
signing job will take; the nightly's dry run of the release grants the same three, as a called workflow needs.

| Setting | Value |
|---|---|
| `enabled` | true |
| `allowed_actions` | `all` |
| `sha_pinning_required` | true |
| `default_workflow_permissions` | `read` |
| `can_approve_pull_request_reviews` | false |
| Variable `NIGHTLY` | `on`: a night's run carries no repository in its event, so this is what lets the schedule run; unset, `long-runs.yml` runs only by hand |
| Labels | `ci:os`, `ci:race-all`, `ci:full` |

Read back: `gh api repos/birdtable/skein/actions/permissions`,
`gh api repos/birdtable/skein/actions/permissions/workflow`,
`gh api repos/birdtable/skein/actions/variables/NIGHTLY` and `gh label list --repo birdtable/skein`.

## The ruleset on main

Named `main`, on the default branch, active, with no one to bypass it.

- **No deletion and no force push** (`deletion`, `non_fast_forward`).
- **Pull requests only** (`pull_request`): no direct push; no approval required, since the reviews
  are the fleet's; squash the only merge method.
- **Required checks** (`required_status_checks`). The branch must be up to date
  with main before it merges (`strict_required_status_checks_policy`), so the tree the checks
  proved is the tree main gets, and `verdict` finds its proof:
  - `verdict` (it waits on the `ci` call of go-lib and is red unless every part of it that was to
    run is green; on a builder's pull request without `ci:full` it either waits, with no run at all,
    or is skipped by another label or a push, which counts as passed; a push to a ready drain
    without `ci:full` proves nothing, so there it runs and is red until the drain is marked ready
    again or labelled). The required checks change from `test`, `static` and `proof` to `verdict`
    when the pull request that made `test.yml` a call of go-lib lands: the swap is made in the
    ruleset then, by an admin.
  - `public-text / public-text`
- **Not required:** the macOS job (go test on `macos-latest`, by `ci:os`), race over every reached package (`ci:race-all`) and the nightly. They
  find what the platform did not give us; they hold nothing.
- **Which systems gate, and why the others do not.** The release's `os` job is `go test` on
  `macos-latest` (arm) beside Linux, and that is the whole gate.
  - *macOS on Intel (`macos-26-intel`) is nightly only.* The same tests that pass on the arm
    hosted macOS runner go red there, each for the host's speed and nothing the code does wrong: git's first
    call takes past gitrun's 10 s deadline (`git config could not be read`, `no credential helper
    is set` in the login test, `roster lag not read: git rev-parse: context deadline exceeded` in
    the acceptance goldens), and the Engine's socket gives no answer to `/event` within 3 s, which
    fails the journey and the closed-guard tests, leaves a test double's nil `ProjectRows` to
    panic under the HTTP server, and leaves `run-records-unsent` files and a `machine.duckdb.wal`
    where the state-folder and dry-stop tests look for none. The acceptance suite takes about 33
    minutes there. Raising the deadlines to fit one slow host would loosen them for every
    machine, so the leg stays in `long-runs.yml` for a person to read and never holds a merge:
    go-nightly runs the `-intel` leg report-only, so it does not turn the night red either.
  - *Windows is not a gate and not in the nightly.* Every drain builds and vets skein for
    Windows, and it runs there built from source (docs/wsl.md), but no CI run tests it and no
    release builds for it. A run by hand on 22 December 2026 passed in 193 packages and failed
    in 39, with 401 of 5,331 tests red, from causes that are the tests' port and not a flake:
    tests that hand the code a Unix path where it wants an absolute one (`/srv/tidy/skein.toml`),
    helpers that run `sh` or `sleep`, file modes Windows does not keep, the gate's own tasks,
    written for a POSIX shell, tests that listen at a socket's path where the Engine now gives
    a named pipe, and git failing to spawn the null device in the account tests (`cannot spawn
    NUL`). Making them pass is the rest of the port, `long-runs.yml` does not run the leg, and
    a repo test holds the matrix to macOS alone.
- **No merge queue:** a drain's pull request is the landing. `test.yml` also answers the merge
  queue's `merge_group` with the drain's checks, but `public-text.yml` runs on pull requests alone
  and would have to answer it first.

Read back: `gh api repos/birdtable/skein/rulesets`, then
`gh api repos/birdtable/skein/rulesets/<id>` for its rules.

## The ruleset on tags

Named `tags`, on `refs/tags/v*` and `refs/tags/**/v*`, active. A published Go version can never be
withdrawn, so a version tag is never moved or deleted (`deletion`, `non_fast_forward`, `update`),
with no bypass actor. It has no `creation` rule: any writer's token can make a version tag, and
`tag.yml` makes the release's through birdtable/ci's tag-push.yml, whose push job holds the workflow's own token (docs/releasing.md),
which needs no setting here. A bypass for the GitHub Actions app is not to be added: a ruleset's
bypass covers every rule in it, so the app would pass `deletion`, `update` and `non_fast_forward`
too, and any job holding `contents: write` could move a version tag. Closing creation, if it is
ever ruled, takes a ruleset of its own, whose one bypass is a dedicated GitHub App. A tag's push runs `verdict` alone.

## Security

| Setting | Value |
|---|---|
| Private vulnerability reporting | on, the only route SECURITY.md names |
| Secret scanning | on |
| Secret scanning push protection | on |

Read back: `gh api repos/birdtable/skein/private-vulnerability-reporting` and
`gh api repos/birdtable/skein --jq .security_and_analysis`.
