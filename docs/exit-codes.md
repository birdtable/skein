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
| 0 | needs you | it finished, and something waits for a person: what it said last, or the line it printed |
| 0 | stopped at | it hit a limit or an interruption, can be resumed, and printed the line that does |
| 1 | failed | it tried and could not, a reading could not be taken, or what it checked does not pass |
| 2 | usage | the command line is wrong: a typo, a flag, an argument, a name the roster does not declare |
| 3 | busy | another run holds what this one needs, such as a round holding the fleet's turn in the Engine |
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
command, the forge program, the hook) passes it on with no line. A tool call the
hook refuses for want of the Engine's answer says the line in its refusal.

| Token | Retry | Meaning |
|---|---|---|
| agents_running | no | an agent has to be stopped or paused first, and it still runs |
| busy | safe | exit 3, busy, where no step named the cause |
| database_down | no | skein-database is not running, and a person's command starts it |
| declined | no | exit 6, declined, where no step named the cause |
| door_mismatch | no | skein and its Engine are of two releases, and a person restarts the Engine |
| engine_down | no | skein's Engine is not running, and a person starts it |
| engine_failed | safe | the call to skein's Engine failed, and the line above names the error |
| engine_restarting | safe | skein's Engine is restarting and did not answer in the wait, and nothing needs starting |
| engine_rested | no | skein's Engine stopped by itself since nothing needed it, and a person starts it |
| engine_slow | safe | skein's Engine runs and did not answer in time |
| engine_unread | safe | skein's Engine did not answer, and whether it runs could not be read |
| event_unread | no | the runtime's event could not be read, so nothing was asked |
| failed | no | exit 1, failed, where no step named the cause |
| fleet_moved | safe | the fleet moved since the plan was made, so nothing was applied |
| needs_yes | no | the command asks before it acts, and there was no terminal to ask at and no yes given |
| no_name | no | the command needs an agent's name, and none was given |
| not_idle | safe | the agent is not idle at its prompt, and only an idle one is paused |
| not_ready | no | exit 4, not ready, where no step named the cause |
| not_set_up | no | skein's Engine keeps no database for the fleet on this machine |
| queued | no | a guard holds the start, and it waits its turn: the lines above say what for |
| refused | no | exit 5, refused, where no step named the cause |
| renamed | no | what was typed is gone, and the line above says what to type |
| start_failed | safe | a start was tried and did not take |
| unsaved_work | no | the agent's work is not committed or not pushed, or could not be read, so it was not stopped or removed (R3) |
| usage | no | exit 2, usage, where no step named the cause |

`--apply`, which is gone, ends on `renamed`, exit 2, and its line says what to type. A command that
asks before it acts ends on `needs_yes`, exit 2, where nobody can answer, and names the line with
`--yes`.

## An agent's verb in `--json`

`fleet start`, `fleet stop`, and `agent start`, `run`, `stop`, `pause`, `send` and `diff` with `--json`
answer once the run ends, with one object on stdout. The person's lines and the reason
line go to stderr, and the exit code is the text form's. A dry run says `planned` for
an agent it would act on, and one of `fleet start` or `agent start` has the whole plan, each
check among it, under `plan`. `agent diff` says `same` or `differs`, with each change under `diff`.

    {"fleet": "acme",
     "agents": [{"name": "hub", "result": "started", "reason": null, "retry": null}],
     "reason": null, "retry": null,
     "ending": {"word": "done", "code": 0}}

A line skein can't read, ending on usage, answers with no agents.

An agent has one entry. Its result is one of: planned, started, resumed, queued, stopped, parked, sent, held, not_started, not_stopped, refused, same, differs, added, imported, removed, renamed, updated, assigned.
Its reason and retry, and the run's, are the tokens above, or null.

## Any other command in `--json`

A command that answers in a shape of its own, such as `status` or `plan`, keeps it. The
rest, which change something or answer in lines, end on one object that says how the run
went. The person's lines go to stderr as well, and the exit code is the text form's.

    {"fleet": "", "dry_run": true,
     "changes": ["write skein.toml"], "lines": ["write skein.toml"],
     "error": null, "reason": null, "retry": null,
     "ending": {"word": "done", "code": 0}}

`agent add`, `import`, `remove` and `rename`, and `assign`, change one agent, and theirs has
`agents` too, after `fleet`: that agent's entry, as an agent's verb has it. A rename's is by
the old name, an import's by the name `--as` gives. A line skein can't read has none.

    "agents": [{"name": "builder-2", "result": "added", "reason": null, "retry": null}]

`changes` is each change made, or in a dry run the ones it would make. `lines` is
what a person reads on stdout, line by line. `error` is the failure's words. `fleet` is
empty where the command does not say its fleet. `hook`, `completion`,
`help`, `skein log` alone and `skein` alone have no answer to `--json`, and refuse it.
A line skein can't read, or flags that say two things, such as `--json` with `--plain`,
end on usage: the object then has no changes, no lines and the reason `usage`.

## The old codes

Earlier releases of skein exited with sysexits' codes, and a script that branched on
them reads these instead:

| Was | Now |
|---|---|
| 2, drift: `plan` or `config diff` found a difference | 0, with the difference printed; `agent diff --json` says `differs` |
| 64, usage | 2, usage |
| 69, a reading not taken | 1, failed |
| 75, refused | 5, refused, or 3, busy, where another run holds what this one needs |
| 78, skein.toml does not pass | 4, not ready, with the line to type; 1, failed, from `skein fleet check` |
