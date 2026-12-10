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
| 3 | busy | another run holds what this one needs, such as a round holding the fleet's turn in the Engine's worker |
| 4 | not ready | something must be set up first: a roster or machine.toml that won't load, an access, a workspace |
| 5 | refused | a guardrail held, or what was asked for is not this run's to do |

The table also holds declined, at code 6, because go-console's session needs
the kind. No skein command ends on it.

## A failure's last line

A run that fails ends on one more line, last, on stderr, so a `--json` run's stdout
stays its objects: why, in a token a script matches, and whether running the
same command again can help. A start that queued says it too, though it exits 0.

    reason: <token> · retry: safe|no|after N s

A command whose exit code is another program's (`skein job`'s
command, the forge program, the hook) passes it on with no line.

| Token | Retry | Meaning |
|---|---|---|
| busy | safe | exit 3, busy, where no step named the cause |
| declined | no | exit 6, declined, where no step named the cause |
| door_mismatch | no | skein and its Engine are of two releases, and a person restarts the Engine |
| engine_down | no | skein's Engine is not running, and a person starts it |
| engine_slow | safe | skein's Engine runs and did not answer in time |
| failed | no | exit 1, failed, where no step named the cause |
| no_name | no | no agent was named, or the name was empty |
| not_ready | no | exit 4, not ready, where no step named the cause |
| queued | no | a guard held the start, and it starts by itself as room frees: exit 0 |
| refused | no | exit 5, refused, where no step named the cause |
| start_failed | safe | a start was tried and did not take, and nothing changed for the agent |
| unsaved_work | no | the stop was refused: the agent's work is not committed or not pushed (R3) |
| usage | no | exit 2, usage, where no step named the cause |

## An agent's verb in `--json`

`up`, `start`, `run`, `stop`, `down`, `park`, `send` and `release` with `--apply --json`
answer once the run ends, with one object on stdout. The person's lines and the reason
line go to stderr, and the exit code is the text form's. A dry run's `--json` is
the plan.

    {"fleet": "acme",
     "agents": [{"name": "hub", "result": "started", "reason": null, "retry": null}],
     "reason": null, "retry": null,
     "ending": {"word": "done", "code": 0}}

An agent's result is one of: started, resumed, queued, stopped, parked, sent, held, not_started, not_stopped, refused. Its reason and
retry, and the run's, are the tokens above, or null.

## The old codes

Earlier releases of skein exited with sysexits' codes, and a script that branched on
them reads these instead:

| Was | Now |
|---|---|
| 2, drift: `plan` or `config diff` found a difference | 1, failed, with the difference printed |
| 64, usage | 2, usage |
| 69, a reading not taken | 1, failed |
| 75, refused | 5, refused, or 3, busy, where another run holds what this one needs |
| 78, skein.toml does not pass | 4, not ready, with the line to type; 1, failed, from `skein check` |
