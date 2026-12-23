# A licence per start: which account a project or a command runs on

**A licence is a named account, and a start says which account it runs on. The project sets
the default, a command can override it for the starts it makes, and the conversation
follows. Every layer above the runtime sees a label; only the runtime adapter knows that a
label is a folder. A move a person pins carries the conversation, and one skein makes on
its own starts fresh with the brief.**

## What is true today

| ask | state |
|---|---|
| a licence per project | built: `account` in `[defaults]`, a kind's file or an agent's file, with the home named in `machine.toml`'s `[accounts] homes`. An account in cswap's rotation can't be pinned, because it has no home of its own (`accounts.Choose`) |
| no felt difference | built as far as it can be: `--settings`, `--plugin-dir` and `--mcp-config` are per agent and outside the home, trust and the mode acceptance are written to the chosen home, and the resume rule reads the home the binding started in. What is left is what skein can't remove, said in the plan |
| an override on the command | built: `--account` on `skein agent start`, `skein agent run` and `skein fleet start` |

## Which licence wins

The first one set decides:

1. `--account` on the command: a person's, never an agent's. It covers the agents that
   command starts, including its queued starts, until each is stopped. A watch restart keeps
   it, because the binding holds it (`account_by = command`). Both are built.
2. `agents/<name>.toml`, then `kinds/<kind>.toml`, then `[defaults]` in `skein.toml`.
3. Nothing, or `auto`: whichever account cswap has active.

`skein fleet start --account work` covers that `skein fleet start`'s starts only, each written to its queued ledger
line as `--fresh` is. `up --account` with `--watch` is refused, as `--past-limit` is: the
watch runs in the Engine's worker, which takes no flags. An agent a lead starts later, or an instance from `skein agent run`, follows the
roster, since a lead can't use the flag. A plain start, with no `--account`, keeps an account an earlier command set, until a
completed `skein agent stop` or `skein agent remove` makes the roster's the one again (`ClearAccountBy`, which
rewrites `account_by` to `roster` and never deletes the binding). `skein agent pause` and the idle sleep
keep it, since the conversation and the worktree stay and the next start resumes them. A
whole project on a licence for good is a line in the project. An adopted hub runs outside this, since skein never chose its account.

![From a pin to a licence](licence-per-start-figures/pin-to-licence.svg)

## Where the logic belongs

Black packages decide, outlined ones change, and the rest are not touched.

![The six layers and what changes](licence-per-start-figures/layers.svg)

| layer | package | what it does here |
|---|---|---|
| L5 | `surfaces/cli` | parses `--account` and passes the word on |
| L4 | `app/lifecycle`, `app/observe`, `app/apply` | gathers the roster, the override, the accounts and the binding as values, then acts on the answer |
| L3 | `domain/roster` | merges agent, kind and project into one pin |
| L3 | `domain/reconcile` | applies the override, resolves the label, says resume, move or fresh, with the reason |
| L3 | `domain/guard` | checks the chosen account (R4), from a `Reading` |
| L3 | `domain/authority` | refuses `--account` from an agent |
| L1 | `engine/store` | the home and the account a session runs on, and whether a command set it (`home`, `account`, `account_by`), in the fleet's bindings |
| L2 | `facts/ledger` | the override of a queued start, and a line for each move |
| L2 | `facts/configrecord` | treats the override as wanted, so it is not drift |
| L1 | `adapters/runtime/claude/accounts` | lists labelled accounts; `machine.toml`'s homes reach it as a value |
| L1 | `adapters/runtime/claude/read` | says if a session is visible from an account |
| L1 | `adapters/runtime/claude/launch` | `CLAUDE_CONFIG_DIR`, trust, `--resume` by id or path |
| L0 | `kernel/spec` | the `Accounts` slot and an account value, label and room. No folder crosses it |

tmux and Superset pass the variable, and Superset clears it for the default home.

![A start through the layers](licence-per-start-figures/a-start.svg)

## Resume or fresh

The decision in `domain/reconcile`, printed in the plan for every start:

![Resume or fresh](licence-per-start-figures/resume-or-fresh.svg)

The check compares the **home**, the config folder behind `CLAUDE_CONFIG_DIR`, by its label,
and the account only inside one home. A home cswap swaps logins in keeps its label, so a
move between homes is read from the home alone. Inside one home, where the account
the start runs on is not the one the binding says wrote the session, Claude would ask whether
to resume another account's session before the brief reaches it. `account_dialog` decides:
`fresh`, the default, starts it fresh with its brief; `resume` resumes the conversation past the
dialog with Claude's own switch, `CLAUDE_CODE_DISABLE_ACCOUNT_DIALOG=1` on the resume (Claude
2.1.339 and later; an older Claude has no such dialog); and `skein fleet report` resumes into the dialog,
and the agent's lead is told through its inbox as the session opens, naming the agent, its kind
and both accounts. An agent with no lead has the line on the ledger instead. Both accounts are
cswap's labels, the binding's from `SKEIN_ACCOUNT` at its start. An unread one is no change:
the start resumes, and on a home cswap rewrites the plan says which account was unread. A binding
whose home is unread (written before the home was recorded) takes today's rule, and a home
that can't be looked in resumes by id, as an unread conversation does (R5). The key
`account_resume` is false unless set. A move is a person's when the account came from `--account`
or from an `account` pinned in the roster, with a value that names an account, and that move
resumes whatever `account_resume` says. A move is skein's own when the account is `auto` or
unset, and that one is the fresh branch above unless `account_resume` is set. Where a resume lands in a home that holds no copy of the transcript,
it names the binding's own path.

An agent that runs is never moved by `--account`: the plan leaves it and says so, and a park
then a start moves it (R3). A changed project pin already acts at a clean stand-down, through
the rollout (`team.go`), and takes the same rule.

## Past a limit

A start is held while a window is at the reserve, 95% by default, and the only way past is
`[guards] account = false`, which is off for the whole machine and stays off. `--past-limit` on `skein agent start` and `skein fleet start` lifts that one hold for that command's starts.
Usage that can't be read still refuses (R5). It is on
`skein agent start`, `skein agent run` and `skein fleet start`. It is a person's: an agent (`SKEIN_AGENT` set) is refused it with
exit 5. Nothing stores it, so `up --past-limit` covers its first round only, a start held in
the queue is released with `skein agent start NAME --past-limit --apply`, and with `--watch` it
is refused, since the Engine's worker takes no flags. The plan says `past it by --past-limit`, the start's ledger line
carries `past_limit`, and where the flag would change nothing the plan says `--past-limit
lifted nothing`. Claude still stops at the real limit, so being
wrong costs a wait, not work. R4's wording changes with it.

## What "no difference" means

| part | result |
|---|---|
| settings, skein's plugin, MCP | same: per agent, outside the home |
| folder trust, the mode acceptance | same: written to the chosen home |
| the conversation | built, seen live: a resume by id or by path continues the same file |
| prompt cache | can't be removed: never crosses organisations, so the first turn resends the conversation, uncached, on the new licence |
| earlier thinking | can't be removed: signed by the organisation; seen live kept in the file and not refused, whether it is sent is unread |
| a person's own `agents/` and hooks | per home: the plan and `doctor` warn of a home with no `agents/` or no hooks in `settings.json` where the default has them, by name and count only. Nothing is written |
| an organisation's policy | per home: `doctor` reports a `policy-limits.json` by the file's name and never opens it, and skein can't change it |
| a move between accounts | the plan names `<old> to <new>`, the transcript's size in MB and that the first turn on the new licence is not cached |

Carrying a conversation carries its content to the other organisation. So the plan names
every move, and `--fresh` starts clean. That is the one difference a person still sees, on
purpose.

## Fits

| rule | result |
|---|---|
| R1, R2, R3, R4, R5 | fit: plan first, roster agents only, no moved live agent, unread stays unread |
| R8, R10 | fit: only the runtime names the variable and the flag, and both are Claude's own |
| R4 | changes: a person may lift the limit's hold for one command |
| `account_resume` | a person's pinned move resumes, skein's own stays fresh unless it is set |
| `account_dialog` | an account changed inside one home starts fresh with its brief, with `resume` resumes past Claude's dialog by its own switch, or with `skein fleet report` resumes into Claude's dialog and the lead is told |

## Decisions

1. **An account is the unit**, named by a label, and a folder never crosses L1.
2. **The choice is made once**, in `reconcile`, and the action carries it.
3. **The binding holds the account** and whether a command set it.
4. **`--account` is a person's**, covers the starts of that command, and writes no file.
5. **A move a person makes resumes; an automatic move stays off**.
6. **A person can lift the limit's hold for one command** (`--past-limit`).

## Rejected

- **`cswap map` per directory.** skein never runs cswap, and an agent's worktree is not a
  stable directory to map.
- **`cswap switch` before a start.** It moves every session on the default home, on the whole
  machine, and it writes an account source.
- **Copying transcripts between homes.** Rejected: Claude refuses ambiguous ids.
- **An override that writes the roster.** A one-off change would become a config edit (R1).
- **Syncing a home's `agents/` and hooks from the default home.** They are a person's files in
  a person's home. skein reports the difference and writes nothing.
