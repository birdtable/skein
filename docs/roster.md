# The roster: skein.toml

`skein.toml` names the project's agents, who each reports to and where each works. It
sits at the root of a git repository of its own. Every example below is one `skein fleet check`
passes as it stands, with `acme` and its repos made up: replace them with yours.

## A small roster

```toml
fleet    = "acme"
skein    = "0.4.0"
launcher = "tmux"
cap      = 2

[agents]
hub       = { kind = "lead", repo = "acme/hq" }
builder-2 = { kind = "builder", reports_to = "hub", repo = "acme/shop" }
```

## The project keys

| key | what it is |
| --- | --- |
| `fleet` | the fleet's name: lower-case letters, digits and `-`. Required. It was `project` until 0.6: that is still read, with a warning from `skein fleet check`, and refused from v0.7. |
| `skein` | the skein version this project pins. Required: `skein fleet check` refuses a file without it. |
| `launcher` | what hosts each agent's session: `tmux`, `superset` or `orca` ([what Orca needs](configuration.md#the-orca-launcher)). |
| `cap` | how many agents may run at once across the project. The machine's own cap also applies, and the lower one holds. |

A project can also set `trust_folders = false` (the start then leaves the trust dialog to a
person), `phase` (the file the project's phase is read from) and `[budgets]`. The
[configuration page](configuration.md) has each of them.

## The agents: `[agents]`

Each line of `[agents]` is one agent, named by its key. The keys an agent's line may hold:

| key | what it is |
| --- | --- |
| `kind` | the kind of agent it is, from `kinds/<kind>.toml`. A starter kind is `builder`, `e2e`, `lead` or `reviewer`. |
| `reports_to` | the agent it reports to. Unset, it reports to the person at the top. |
| `repo` | the repository it works in, `owner/name`. |
| `team` | the team the agent belongs to, for the cap's share and the run log. |
| `worktree` | the name of its own folder and branch. Unset, the agent's name is used. |
| `dir` | a folder that already exists to adopt, instead of one skein makes. |
| `start` | `auto` (skein starts it with the roster) or `on-demand` (only `skein agent start`, or a note sent to it, starts it). |
| `summary` | one line of what the agent is responsible for. The brief tells the agent it at every start. |

An agent's own file, `agents/<name>.toml`, holds its exceptions, and the kind's file,
`kinds/<kind>.toml`, holds what the kind runs with (its model, permission mode, allow rules and
MCP servers). A key set in the agent's file wins over the kind's, and the kind's wins over
`[defaults]` in `skein.toml`:

```toml
# skein.toml
[defaults]
effort = "high"
```

```toml
# agents/builder-2.toml: builder-2 alone runs on a different model
model = "claude-sonnet-5-5"
```

## Checking a roster

`skein fleet check` reads the file and says what is wrong, at its file and line, and suggests the
name you meant when a key is misspelt. It changes nothing. Run it after each edit:

```console
$ skein fleet check
ok  2 agents, 0 teams, 2 kinds, depth 2
```

`skein agent show <agent>` prints what an agent gets and the file and line each value came
from.
