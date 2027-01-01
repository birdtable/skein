<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/mark/skein-banner-dark.svg" />
    <img alt="Skein" src="docs/mark/skein-banner-light.svg" />
  </picture>
</p>

Skein makes working with a lot of Claude Code agents predictable and manageable. You write down who's on the team, what each one does and what it may not do. Skein starts them from those files, blocks the commands you ruled out, and never runs more at once than you allow.

It's built on Claude Code, and every agent is an ordinary Claude session. It runs on your own computer: macOS, Linux, or Windows through WSL. It's below 1.0, so commands and settings can still change.

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/images/team-dark.svg" />
    <img width="880" alt="A team of eighteen agents, nine of them running. A hub, a steward, a planner and an architect report to you. Three leads and an end-to-end tester report to the hub. Builders, reviewers, a fixer and a designer report to their lead." src="docs/images/team-light.svg" />
  </picture>
</p>

Claude Code runs one agent well. Run ten and the rest is yours to remember: which one has work it hasn't pushed, what you told each of them, which to start next. Skein keeps that for you. A team can have far more agents than run at once, because most of them can be off until there's work for them. The picture is one way to set it up, and yours can look different.

## Start with two

One agent builds and one reviews. Skein calls a team a fleet, and the file that lists it, `skein.toml`, the roster:

```toml
fleet    = "acme"
skein    = "0.8.2"
launcher = "tmux"
cap      = 2

[agents]
reviewer = { kind = "reviewer", repo = "acme/shop" }
builder  = { kind = "builder", repo = "acme/shop", reports_to = "reviewer" }
```

Each role has a file of its own. This is `kinds/reviewer.toml`:

```toml
model  = "opus"
effort = "high"
deny   = [{ rule = "Bash(git push *)", why = "The builder pushes. Send it what you found." }]
```

When the reviewer tries to push, the command doesn't run and it reads this:

```text
skein: the roster denies Bash(git push *) (kinds/reviewer.toml:3 deny), which
"git push origin main" matches: The builder pushes. Send it what you found.
```

That catches mistakes. It isn't a sandbox: Skein sees `git push` inside `sh -c`, but not inside a script the agent runs.

## Try it

You need Claude Code and `gh`, both signed in, git and tmux.

Know this first. Skein runs in the background as you, with your logins, and stores none of them. It clones your repository into its own folder, so your copy isn't touched, and marks that folder as trusted in Claude. The builder edits files there without asking, and asks before it pushes. [What you're trusting](SECURITY.md).

On an Apple silicon Mac with macOS 15 or later:

```bash
curl -fLO https://github.com/birdtable/skein/releases/download/v0.8.2/skein_0.8.2_darwin_arm64.tar.gz
mkdir -p ~/.local/bin   # add this folder to your PATH if it isn't there
tar -xzf skein_0.8.2_darwin_arm64.tar.gz -C ~/.local/bin --exclude '*.md' --exclude LICENSE --exclude '*NOTICE*'
```

Use `curl`. The programs aren't signed yet, and a Mac won't open a copy your browser downloaded. [Other systems, packages and removing it](docs/install.md).

Make a folder with `git init` and save `skein.toml` and `kinds/reviewer.toml` in it. Change both `acme/shop` lines to a GitHub repository of yours. The builder needs no file, because Skein comes with one. Then, in that folder:

```bash
skein fleet check              # are the files right?
skein fleet start --dry-run    # what would start, changing nothing
skein fleet start
skein agent                    # who's there and what each is doing
skein agent send builder "Fix a typo in the README. Tell the reviewer when it's pushed."
skein agent attach builder     # watch it and say yes to the push
skein agent attach reviewer    # read what it found
skein fleet stop               # when you're done
```

`attach` tells you which keys bring you back.

We run our own fleets in [Paradev](https://paradev.com), an open-source app that gives each agent its own workspace and marks the ones that need you. To use it instead of tmux, set `launcher = "superset"`, its old name. [Setting it up](docs/configuration.md#paradev).

## What Skein does for you

- **Who's who.** The roster says who exists and who reports to whom. It's in git, so a change to the team can be reviewed and undone.
- **The same start every time.** Each agent gets its model, its rules, its role and its own last note on where it was.
- **Agents can be off.** A note to one that's off waits for it and starts it.
- **Limits.** Past `cap`, agents wait their turn. You can also [hold starts](docs/configuration.md) when memory or your Claude usage runs short.
- **Unpushed work stays.** An agent with unsaved or unpushed work isn't stopped. You can pause it, and the work stays where it is.
- **Less chatter.** Agents can only send each other so many notes, because each one costs tokens to read.

## Roles are yours

There are no fixed roles. Hub, lead, engineer, designer: you name them, and each gets its own model, effort, rules and card. Skein comes with settings for a builder, a reviewer, a lead and an end-to-end tester, to use or change.

A card is a page of Markdown that says how the role works, like `kinds/reviewer.md`:

```markdown
Review one branch at a time. Say what's wrong and where. Don't fix it yourself.
```

The agent gets its card at every start. It can still forget what a card says, so put anything that must hold in `deny`.

## What's Claude's and what's Skein's

Claude Code does the work: the model, the tools, the conversation, its own permissions. Skein adds the list of who's who, the notes between agents, the starting and stopping, and a second check on each command. Where Claude Code has a feature that does the job, we'd rather use it than build our own.

For one job in one session, [Claude's own agent teams](https://code.claude.com/docs/en/agent-teams) may be all you need. If you want fixed steps, where a review must pass before work moves on, [Gas City](https://github.com/gastownhall/gascity) has them and Skein doesn't.

## Known issues

Skein is young, and these are the faults you're most likely to meet in 0.8.2. We plan to fix them in 0.9.

- **The `skein` screen is slow with several large teams.** It opens at once, then takes eight or nine seconds to fill in on a busy Mac. With two teams it took about one.
- **It still uses more of your computer than it should.** With over 30 Claude sessions on a Mac, Skein itself took about a third of one core and 1 GB of memory. 0.8.2 already takes much less than 0.8.1.
- **Some commands aren't checked.** Claude Code can run commands from inside a skill file or a mod, and Skein doesn't see those yet.
- **A long card gets cut.** Skein hands over about 9,500 characters at a start, its own notes included. The rest of the card is left out, and the agent is told to read the file.

Found another one? [Open an issue](https://github.com/birdtable/skein/issues).

## More

[How it works](docs/how-it-works.md) · [Commands](docs/commands.md) · [The roster file](docs/roster.md) · [Configuration](docs/configuration.md) · [Changes](CHANGELOG.md) · [Contributing](CONTRIBUTING.md)

[Apache-2.0](LICENSE), with its [NOTICE](NOTICE).
