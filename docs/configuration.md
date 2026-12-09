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
restart_max = 5        # held after this many starts that went down by themselves
restart_window = "2h"  # counted over this long, back from the last start
restart_gap = "1m"     # the pause before a second restart, doubled for each after it
feed_for = "5s"        # the longest a round reads the agents' transcripts for
```

| Key | Default | What it does |
| --- | --- | --- |
| `every` | `1m` | The longest the worker goes between rounds when nothing changes. A change to it takes effect at the next round. `skein check` refuses a value that is not a time, or one outside 10s to 1h. |
| `restart` | `true` | A round starts again an on-demand agent that went down with live work: it crashed, or it exited on its own. The start goes through the plan, under every one of R4's checks. |
| `restart_after` | `30m` | The least time from such an agent's last start to its restart. An agent that ends as soon as it starts is not started every round. `skein check` refuses a value that is not a time. |
| `restart_max` | `5` | An agent, on-demand or always-on, that went down by itself after each of its last this many starts in `restart_window` is held: no round starts it again, its lead is told once, and `skein start` naming it starts it. `skein check` refuses a negative count. |
| `restart_window` | `2h` | How far back from an agent's last start its starts are counted. `skein check` refuses a value that is not a time. |
| `feed_for` | `5s` | The longest a round spends reading the agents' transcripts into the fleet's record, which the item budgets and the context warnings are read from. Files are read newest first; what the bound leaves waits for the next round, and status says how many wait. `skein check` refuses a value that is not a time. |
| `restart_gap` | `1m` | The pause before a restart of an agent that went down by itself twice or more in the window, doubled for each further start: 1m, 2m, 4m. The first restart is at once. `skein check` refuses a value that is not a time. |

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

Only starts that ended by themselves count toward `restart_max`. A close, a
park, a stand-down asked for or a session that expired ends the run, and the
count starts again from the next start.

## `[notify]` quiet_after (machine.toml)

An agent idle at its prompt while it holds live work, an open ticket or work in
its folder that no remote holds, is told to its lead once for each idle spell.
`quiet_after` in machine.toml's `[notify]` table says how long it may sit idle first.

```toml
[notify]
quiet_after = "30m"
```

| Key | Default | What it does |
| --- | --- | --- |
| `quiet_after` | `30m` | How long an agent may be idle on live work before its lead is told. `skein check` refuses a value that is not a time. |

## `[report]`

The morning report (`skein report`) has a section called the night in numbers.
For each agent and for the fleet, it counts what happened in the report's span:

- restarts;
- turns that failed at the usage limit;
- turns that failed for any other reason;
- the minutes its sessions ran.

The counts come from the events skein-engine keeps. A count it could not read
says unread, never 0. `[report]` says which counts are worth a flag under the
table, and how near a session's start a note's delivery is for the report to
count the note as the wake that started it.

```toml
[report]
wake_within = "1m"     # a note delivered this near a session's start woke it
restarts_flag = 3      # flag an agent restarted this often in the span
failed_turns_flag = 3  # flag an agent with this many failed turns
```

| Key | Default | What it does |
| --- | --- | --- |
| `wake_within` | `1m` | A note delivered to an agent within this time of a session's start counts as the wake that started the session. `skein check` refuses a value that is not a time, `never`, or one past 10m: past it, a note to a session already at work would read as its wake. |
| `restarts_flag` | `3` | An agent with at least this many restarts in the span is flagged. A compact or a clear is not a restart. `0` flags nothing. `skein check` refuses a value below 0. |
| `failed_turns_flag` | `3` | An agent with at least this many failed turns in the span is flagged. A turn that failed at the usage limit is counted under limits hit, not here. `0` flags nothing. `skein check` refuses a value below 0. |
