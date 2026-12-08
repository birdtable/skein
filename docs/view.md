# The view

The Engine serves Skein Web, a read-only page of every project on the machine, on
`127.0.0.1:7420` (machine.toml's `view_addr`) and nowhere else, for as long as it runs: what
each agent is doing, its conversations with the others, and the project as it was earlier. It
writes nothing, loads nothing from elsewhere, and answers only to loopback's names. `skein view`
says where it answers, opened on the project you are in, and serves nothing itself; where
nothing answers, it says so and names `skein engine start`. To read it from a phone, put
Tailscale in front of it:

```bash
skein view
tailscale serve --bg http://127.0.0.1:7420
```

On macOS, `skein setup --apply` takes away the launchd agent that served the page before the
Engine did, so the Engine can take its address. `?demo=1` shows the page on made-up data.

<!-- view-screens -->
<p align="center"><picture>
  <source media="(prefers-color-scheme: dark)" srcset="images/view-home-dark.png">
  <source media="(prefers-color-scheme: light)" srcset="images/view-home-light.png">
  <img src="images/view-home-light.png" width="760" alt="The projects home: the machine, what needs you across every project, each project, and the capacity planner">
</picture></p>

<p align="center"><picture>
  <source media="(prefers-color-scheme: dark)" srcset="images/view-graph-dark.png">
  <source media="(prefers-color-scheme: light)" srcset="images/view-graph-light.png">
  <img src="images/view-graph-light.png" width="760" alt="skein view: the fleet as a graph, you at the top, the hub, each team in its box, and the overview in the panel">
</picture></p>

<p align="center"><picture>
  <source media="(prefers-color-scheme: dark)" srcset="images/view-agent-dark.png">
  <source media="(prefers-color-scheme: light)" srcset="images/view-agent-light.png">
  <img src="images/view-agent-light.png" width="760" alt="An agent selected: its chain, reports and partners stay strong and the rest is muted, and the panel shows what it is doing">
</picture></p>

<p align="center"><picture>
  <source media="(prefers-color-scheme: dark)" srcset="images/view-chat-dark.png">
  <source media="(prefers-color-scheme: light)" srcset="images/view-chat-light.png">
  <img src="images/view-chat-light.png" width="760" alt="Chat: a conversation between two agents, rebuilt from both transcripts, with its provenance">
</picture></p>

<p align="center"><picture>
  <source media="(prefers-color-scheme: dark)" srcset="images/view-replay-dark.png">
  <source media="(prefers-color-scheme: light)" srcset="images/view-replay-light.png">
  <img src="images/view-replay-light.png" width="760" alt="Replay: the fleet as it was two hours ago, the scrubber amber, every number as of then">
</picture></p>

<p align="center"><picture>
  <source media="(prefers-color-scheme: dark)" srcset="images/view-list-dark.png">
  <source media="(prefers-color-scheme: light)" srcset="images/view-list-light.png">
  <img src="images/view-list-light.png" width="760" alt="The list: every agent by team, what it is doing, for how long, its context and messages">
</picture></p>

<p align="center"><picture>
  <source media="(prefers-color-scheme: dark)" srcset="images/view-phone-graph-dark.png">
  <source media="(prefers-color-scheme: light)" srcset="images/view-phone-graph-light.png">
  <img src="images/view-phone-graph-light.png" width="390" alt="On a phone: skein view: the fleet as a graph, you at the top, the hub, each team in its box, and the overview in the panel">
</picture></p>

<p align="center"><picture>
  <source media="(prefers-color-scheme: dark)" srcset="images/view-phone-list-dark.png">
  <source media="(prefers-color-scheme: light)" srcset="images/view-phone-list-light.png">
  <img src="images/view-phone-list-light.png" width="390" alt="On a phone: the list: every agent by team, what it is doing, for how long, its context and messages">
</picture></p>
<!-- /view-screens -->
