# Configuration

What a roster's `skein.toml` sets beyond its agents, one table at a time:
each key, what it does, its default, and what `skein check` refuses.

## `[sweep]`

The Engine's worker runs a round of the plan whenever something changes:
the ledger, the roster, memory freed. `[sweep]` says how often it runs one
anyway, and whether that round starts again an on-demand agent that went
down with its work unfinished.

```toml
[sweep]
every = "1m"           # a round at least this often
restart = true         # start a down on-demand agent with live work again
restart_after = "30m"  # but not sooner than this after its last start
```

| Key | Default | What it does |
| --- | --- | --- |
| `every` | `1m` | The longest the worker goes between rounds when nothing changes. A change to it takes effect at the next round. `skein check` refuses a value that is not a time, or one outside 10s to 1h. |
| `restart` | `true` | A round starts again an on-demand agent that went down with live work: it crashed, or it exited on its own. The start goes through the plan, under every one of R4's checks. |
| `restart_after` | `30m` | The least time from such an agent's last start to its restart. An agent that ends as soon as it starts is not started every round. `skein check` refuses a value that is not a time. |

Live work is either of:

- an open ticket on the agent's ledger line, open by the forge's own state;
- a commit or a change in its folder that no remote holds.

An open pull request alone is not live work. When its CI run ends, whoever
pushed it gets a note, and the note wakes them.

An agent stays down when a person or a lead stopped it, parked it or asked it to stand down
since its last start: the next round never undoes a park. An agent whose live
work could not be read stays down too, and `plan` says why. An always-on agent
was already started again whenever it went down. `[sweep]` adds only the
on-demand ones.
