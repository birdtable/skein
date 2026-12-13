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
| A drain's pull request once it is not a draft (marking it ready starts the run; a push runs no job unless it carries `ci:full`, so after one set it back to draft and ready again, or give a label again; one opened ready runs nothing until labelled), or one labelled `ci:full`, a draft or not, which a push runs again | `changes (shared)`, birdtable/ci's changes action, and then `changes` read the diff against the base; then `test`, one check over `go test <domain>` (a job a domain of `gate/domains.txt`: every domain on a whole tree, else those that hold a package the change reaches), `race <domain>` (the packages of `gate/race.txt` under race; `race cli fleet` and `race cli other` split cli's tests by name) and `hook gate`; `static`, one check over `static <domain>` (gofmt, vet and lint) and, on a whole tree, `static modules and workflows` (gofmt of every file, actionlint, the modules, and the vulnerabilities and licences when the modules change); a change to documents alone runs `docs` and skips the rest; and `proof`: vet and build for every system (when a reached package has OS code), the page's tests in Chromium (when the view, the surfaces or the page is reached) and the linked-TMPDIR run (when kernel, facts or adapters is), all of them on a whole tree, in jobs side by side; when test, static and proof pass on a drain, `proved` records the tree | `test.yml`, ubuntu |
| A push to main | no test again: `cache` alone writes the Go caches the next drain reads | `test.yml` |
| A `v*` tag | `verdict` finds the green proof of that tree, and is red without one; the release workflow runs go test on macOS (`os`) before it publishes | `test.yml` |
| The release, by hand at a tag | the guard; `verdict`, the tree's drain proof; `build` and `rebuild`, compared byte for byte; `install` on Linux and macOS; then `publish` | `release.yml` |
| Every night, and by hand | macOS (arm and Intel), race on every package, the store's writer for five minutes, the suite three times shuffled, fuzz, the journeys in WebKit and Chromium, vulnerabilities, licences, every commit's secrets, the release dry run; it reports on one standing issue (birdtable/ci's nightly-report: a red night opens it, a green one closes it) and never holds | `long-runs.yml` |
| By hand | one test, many times, on one system at one commit | `flake-hunt.yml` |
| On a pull request's label | on a drain, `ci:os` the macOS job (`os-shard`, go test of every package, under the one check `os`) and `ci:race-all` every package under race, a job a domain; `ci:full` on any pull request runs the drain's jobs, all on Linux: macOS comes with `ci:os` alone, beside `ci:full` on a pull request that is not a drain's | `test.yml` |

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

On, with every action pinned to a full commit sha, and a token that reads and approves nothing.
The workflows set `permissions: contents: read` themselves. Only `verdict` also reads the runs
and artifacts, the nightly's `report` writes issues and its `keeper` re-enables the schedule. The
release sets `contents: write` for its own run alone.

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
  - `test` (it waits on `shard`, `race` and, where the change can move the hook binary, `hook-gate`)
  - `static`
  - `proof` (it runs on a drain's pull request; on a builder's, `test`, `static` and `proof` without
    `ci:full` either wait, with no run at all, or are skipped by another label or a push, which
    counts as passed; a push to a ready drain without `ci:full` proves nothing, so there the three
    run and are red until the drain is marked ready again or labelled)
  - `public-text / public-text`
- **Not required:** the macOS job (`os`) and
  `race-all`, and the nightly. They find what the platform did not give us;
  they hold nothing.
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
    machine, so the leg stays in `long-runs.yml` for a person to read and never holds a merge.
  - *Windows is not a gate and not in the nightly.* skein does not support Windows as a system
    (docs/wsl.md), and a run there fails in 60 packages and over a thousand tests, from causes
    that are the port itself and not a flake: go-proc refuses to start the test stand-ins (`the
    run is refused and its program was not started`, behind most of the acceptance tests), git
    fails to spawn the null device the account tests point its config at (`cannot spawn NUL`),
    the project registry cannot be read at the path the test gives it, and the view's every route
    answers 500. Making them pass is a port, and `long-runs.yml` does
    not run the leg, and a repo test holds the matrix to macOS alone.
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
