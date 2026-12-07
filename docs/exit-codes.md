# Exit codes

<!-- Written from internal/kernel/ending by TestExitCodesDocumented, which fails
while the two differ. SKEIN_GOLDEN=write go test ./internal/tooling/repo
-run '^TestExitCodesDocumented$' writes it again. -->

Every skein command ends on one kind of skein's table (`internal/kernel/ending`,
checked by go-run/exit): a closing word a person reads and a code a script
branches on. The code says what a script can do next, and the word tells
apart the kinds that share one. `skein --help` ends on the same codes, on one
line.

| Code | Word | Meaning |
|---|---|---|
| 0 | done | it did what was asked, or there was nothing to do |
| 0 | needs you | it finished, and something waits for a person: the line it printed, such as a dry run's --apply |
| 0 | stopped at | it hit a limit or an interruption, can be resumed, and printed the line that does |
| 1 | failed | it tried and could not, a reading could not be taken, or what it checked does not pass |
| 2 | usage | the command line is wrong: a typo, a flag, an argument, a name the roster does not declare |
| 3 | busy | another run holds what this one needs, such as the round lock or a project's watch |
| 4 | not ready | something must be set up first: a roster or machine.toml that won't load, an access, a workspace |
| 5 | refused | a guardrail held, or what was asked for is not this run's to do |

The table also holds declined, at code 6, because go-console's session needs
the kind. No skein command ends on it.

## In `--json`

A `--json` answer is one object, and its `ending` key says how the run ended:
the word and the code, such as `{"word": "failed", "code": 1}`. `report`,
`start`, `up` and `usage` do not carry it yet. A run that stops before it has
an answer prints its error and no object.

## The old codes

Until #3453, skein exited with sysexits' codes, and a script that branched on
them reads these instead:

| Was | Now |
|---|---|
| 2, drift: `plan` or `config diff` found a difference | 1, failed, with the difference printed |
| 64, usage | 2, usage |
| 69, a reading not taken | 1, failed |
| 75, refused | 5, refused, or 3, busy, where another run holds what this one needs |
| 78, skein.toml does not pass | 4, not ready, with the line to type; 1, failed, from `skein check` |
