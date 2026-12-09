# Contributing

Thanks for looking. Issues and pull requests are welcome. For anything bigger than a small
fix, open an issue first, so we can agree on the shape before you build it.

## Building and testing

You need Go 1.27 or later, and Node only to build the view's page.

```bash
go tool -modfile=tools/hatch.mod hatch hook arm   # once per clone: the pre-commit and pre-push hooks
go tool -modfile=tools/task.mod task build        # ./skein
go tool -modfile=tools/task.mod task pre-push     # what a branch push runs: static checks in seconds, format, vet, lint, secrets, no test
go tool -modfile=tools/task.mod task check        # what a push to main runs, every member marked full too
go tool -modfile=tools/task.mod task verify       # before a merge: check, the race detector, and the view's browser checks
go tool -modfile=tools/task.mod task --list       # every task
```

The tests never start a real session, and never run `claude`, `tmux` or `superset`.
They run fakes that print fixtures. Keep it that way: a test that needs one of those hands
the code a fake.

## What runs on a push

A push runs the push tier through the pre-push hook (`task pre-push`, the full one on main), and
`task verify` runs before a merge. A push to `main` is refused while a `docs/register` row still
holds the `PR_LINK` placeholder (`hooks/pre-push`, the push tier's `task register-placeholder`); a
branch may carry it until its pull request has a number.

The workflows in `.github/workflows` are `release.yml` (builds and publishes a release, started
by a person naming its tag), `test.yml` (a pull request's tests and a drain's proof),
`long-runs.yml` (the long checks, every night and by hand), `public-text.yml` (the text a pull
request would publish), and `module.yml` and `go-live.yml` (a published version fetched through
the Go proxy, and installed on a clean CI runner, each started by a person).

## A change

- One change per pull request, with its test. A bug fix comes with the test that failed
  before it.
- Documentation lands in the same pull request as the behaviour it describes.
- A commit message says what is true now, with a body that says why.
- Examples and fixtures use made-up names: a project called `acme`, agents like `hub` and
  `builder-2`, a host called `box`, and `example.com`.
- Anything that changes something on the machine shows its plan first, and does it only with
  `--apply`.
- Never commit a secret. The commit and push tiers run gitleaks over the change.

## Reporting a problem

Open an issue with the command you ran, what it printed, what you expected, and
`skein version`. Report a security problem privately, as [SECURITY.md](SECURITY.md) says.
