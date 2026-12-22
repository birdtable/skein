# The launcher contract, for a launcher another owner writes

A launcher hosts a process and knows nothing of what runs in it. This page is the
contract a launcher keeps, method by method, and the suite that tests it. A launcher
written outside this repo keeps the same contract and runs the same suite. How to add one
to skein's own tree is in [extending.md](extending.md#a-launcher).

The contract is `spec.Launcher`, in `internal/kernel/spec`. Each section below quotes a
method's own comment, which is the contract, and says which row of the suite holds it. When
a method is added to the interface, `TestLauncherContractDoc` fails until the page has its
section.

## The suite

`internal/adapters/launcher/launchertest` is the suite. A launcher's test hands `Run` a
`Case`: the launcher, a command it can host, and the few things the suite cannot read
through the interface (the pid the launcher names for a session, and the process the session
runs as, read from the process table). A row the launcher's stand-in cannot serve is named
in `Case.Skip` with its reason, and the suite says it as it skips. Run it with:

```bash
go test ./internal/adapters/launcher/claudebg/ -run TestContract
```

Any launcher's own `TestContract` is the same command with its package. A launcher passes
when every row passes or is skipped with a reason.

## The launchers here

| launcher | hosts a session as | what it can't do |
|---|---|---|
| `tmux` | a tmux session | name the session's pid |
| `superset` | a Superset workspace | name the session's pid |
| `orca` | a terminal in Orca | label a terminal, so its own record says which are skein's; open Orca; outlive Orca's terminal host |
| `claude` | nothing yet: `claude --bg` is a stub | run anything |

What Orca needs before its first start, and where we have seen it run, is in
[configuration.md](configuration.md#the-orca-launcher).

After a restart Orca brings an agent's old tab back as an empty shell. A start closes it first,
when Orca lists it and nobody has used it since. Orca lists no tab that nobody has opened since the
restart, so such a tab stays, an empty shell, until the agent's next start after someone opened it.

Superset (Paradev, by its new name) keeps an agent's old tab too, and opening one runs the agent
again, in a terminal skein knows nothing of. It does so only for an agent its own hook told it of,
and never for a terminal closed on purpose. So skein starts an agent without the names that hook
looks for, and a start first closes each terminal skein made for that agent before, one that already
ended too. What that costs: Superset shows no status of its own for the agent. A shell someone opened
in the old tab is left, and the start's line names it; Superset doesn't say whether it was used. An
old terminal that can't be read or closed ends the start. One case the launcher can't close: an agent
an older skein started, brought back by a click before the next start. The start is refused while it
runs, naming its pid; close its tab and start again. We read this in Superset's code of December 2026
and have run it only against the stand-in.

Suite row `restart`: after a restart and a start, twice over, the agent has one session and one
place in the launcher's program. A launcher whose stand-in plays no restart skips it, saying so.

## The handle

A handle is the launcher's own record of a session: opaque to everything else, and kept as
JSON. A launcher builds one with `spec.NewHandle` and refuses another's with
`spec.CheckHandle`. This is one, as `Start` returns it:

```json
{"launcher": "box", "agent": "builder-2", "key": "acme_builder-2", "state": {"pane": "%3"}, "version": 1}
```

`launcher` is the launcher's `Name`, `agent` the agent it was started for, `key` is durable
and names the session, `state` is the launcher's own, and `version` is `spec.HandleVersion`.
The suite's start row holds the first four and the version.

## Start

> Start hosts c for agent and returns its handle, labelled for project.

Suite row `start`: the handle is the launcher's, for the agent, with a key and this
build's version; the launcher holds the session; and the pid it names is the pid the
session runs as.

## Resume

> Resume hosts c again in h. ErrNotSupported without NativeResume.

No row of its own: the suite starts sessions and does not resume them.

## Close

> Close ends h, waiting up to grace. Closing a closed session is not an error. Whether it is safe to close is the caller's, never this: an agent stops only after it stands down.

Suite row `close`, its park half: a close with no stand-down ends the session, and a second
close is no error.

## Send

> Send types text into h. ErrNotSupported without Send.

Suite row `send`: where `Capabilities` say it sends, text reaches a held session and a
closed one is an error; where they say not, it is `ErrNotSupported`.

## List

> List is every session this launcher holds for project, by its label, never by a name prefix.

Suite row `list`: the project's listing holds the session by its key and another project's
does not.

## State

> State is whether h is still held, with h as the launcher reads it now: a short-lived id read again.

Read in the `start` and `close` rows: a started session is held, a closed one is gone, and
what could not be read is unread, never gone. A gone session's exit status is set only where
the launcher read it: tmux leaves it unset, never 0, for a session whose tmux reports a crash
as 0 ([wsl.md](wsl.md#windows-itself-through-psmux)).

## Name

> Name is the value of skein.toml's launcher that picks this one.

Held by the `start` row: the handle's `launcher` is this name.

## Capabilities

`Capabilities` has no comment of its own: `spec.LauncherCaps` says, field by field, what
the launcher can do, and the planner asks before it promises. The suite reads `Send` from it.

## CloseSettled

> CloseSettled ends h, waiting up to grace, only if s.Check is nil: a session that is not settled is refused with ErrNotSettled and Check's words, and nothing is touched. Closing a closed session is not an error.

Suite row `close`, its stop half: a close of a dirty session is refused with
`ErrNotSettled` and the session is still held; a close of a settled one ends it, and
closing it again is no error.

## Open

> Open is the command that reaches h in the person's own terminal, and false for a handle this launcher does not hold or cannot name a command for. It runs nothing: the person runs it.

Suite row `open`: a held session opens by a line a person runs, and a handle of another
launcher's does not.

## Outside

> Outside is every session the launcher holds for project that skein did not start. Where it cannot say, it is ErrOutsideUnread and no list: unread is never an empty list.

Suite row `outside`: a session skein did not start is in `Outside` and never in `List`, and
skein's own is in `List` and never in `Outside` (R2).
