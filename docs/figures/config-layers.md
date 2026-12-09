# How an agent's configuration is merged

![Five levels, from default at the bottom to agent at the top, feed a merge. Each key merges by its class: override, strictest, grant, deny or accumulate. The result is one Effective configuration per agent.](config-layers.svg)

An agent's configuration can be set at five levels. skein merges them into one
**Effective** configuration for that agent. Each key merges by its **class**, which says
how a more specific level's value meets a more general one's.

## The levels, most general first

| Level   | File                 | What it sets                                                                 |
| ------- | -------------------- | ---------------------------------------------------------------------------- |
| default | skein's own          | `remote_control` on. Every other unset key is left to Claude's own default.  |
| machine | `machine.toml`       | Limits, denies and `env`, never a model. A person writes it.                 |
| project | `skein.toml`         | `[defaults]` for every agent: model, allow, deny, plugins, account and more. |
| kind    | `kinds/<kind>.toml`  | What every agent of a kind shares, and the kind's own `max`.                 |
| agent   | `agents/<name>.toml` | Any key the key table lets an agent set.                                     |

Not every level may set every key: the key table says which levels may set each one.

## The five classes

The classes with keys today are five of those
[`classes.go`](../../internal/domain/roster/internal/classes/classes.go) names. The keys in
each are the ones the
[key table's golden file](../../internal/domain/roster/internal/classes/testdata/key-table.golden)
holds.

| Class      | How the levels meet                                                  | Keys today                                                                                                                                                                                                                                                                                                                              |
| ---------- | -------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| override   | The most specific level that sets it wins.                           | `model`, `effort`, `context`, `resume_max`, `subagent_model`, `permission_mode`, `mcp_strict`, `account`, `account_resume`, `account_dialog`, `priority`, `idle_timeout`, `park_after`, `idle_notice_after`, `context_warn`, `context_window`, `message_window`, `remote_control`, `start_prompt`, `chrome`, `launcher`, `start`, `ask_mode`, `cross_session_inbound`, `env`, `worktree`, `summary` |
| strictest  | The lowest value any level sets wins, and none can loosen it.        | `context_max`, `message_max`, `message_ceiling`, `max`                                                                                                                                                                                                                                                                                  |
| grant      | The most specific level's list replaces the others whole.            | `allow`, `mcp`, `add_dirs`                                                                                                                                                                                                                                                                                                              |
| deny       | Every level's list adds to the others.                               | `deny`, `mcp_deny`                                                                                                                                                                                                                                                                                                                      |
| accumulate | Each level appends to the list, most general first.                  | `plugins`                                                                                                                                                                                                                                                                                                                               |

`env` is an override key applied variable by variable: the most specific level that sets a
variable wins it.

## The Effective configuration

There is one per agent. Every value in it keeps its source: the level, the file and the
line that set it. Its sha256 hash is recorded at every start, so a run can say which
configuration it ran under. `skein config show` prints it, values and sources. Its notes
say what a level asked for that it does not hold, and `notices to a person: none, by
skein.toml` where the project's `[notify]` sets `operator = "none"`, a project key no agent
merges.

## Keeping the figure true

The figure is drawn by hand. When a class is added or renamed in `classes.go`, or a level is
added in [`internal/config/keys.go`](../../internal/config/keys.go), change the figure and
this page in the same commit.
