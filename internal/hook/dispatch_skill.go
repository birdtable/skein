package hook

// DispatchSkill is the plugin's dispatch skill: a lead hands a ticket to an
// agent in one step. The ticket is a GitHub issue and the message
// is its url, so the dispatch carries no report (skein send holds a
// message to 1,000 characters by design). skein agent send starts or
// resumes the agent with the url as its first prompt, and a dispatch
// never waits for the agent's lead. It names no brace, cd, && or
// semicolon, so Claude asks a person about none of it.
const DispatchSkill = `---
name: dispatch
description: Hand a ticket to one of your agents in one step: find or open its GitHub issue, send the issue's url, log the dispatch.
---

Hand the ticket to the agent named, and nothing more. Do this, in order:

1. Make sure the work is a GitHub issue. Look for it with ` + "`gh issue list --search \"<words>\" --state open`" + `.
   If there is none, open one with ` + "`gh issue create --title \"<title>\" --body \"<what, for whom, the test>\"`" + `:
   it prints the issue's url. The issue holds the brief; the message carries only its url.
2. Send the url to the agent: ` + "`skein agent send <agent> <issue url> --apply`" + `. With --dry-run in
   place of --apply it only shows what it would do. skein starts the agent, or resumes it, with the url as its first
   prompt, and does not wait for the agent's lead. It stays within your team: an agent outside
   it is refused, and the refusal says so.
3. Write one line in your team's run log: ` + "`DISPATCH (<your name>): <agent> <- <issue url>`" + `.
   Cite only facts that cannot move: an issue url, a ticket, a sha.
4. Say who got which issue, and carry on. Do not wait for the agent: it reports to you when the
   pull request is ready.

If skein agent send says the agent is queued (the cap, the machine or the account), say so and
carry on: the start happens when the room is there. If it refuses, report the refusal
as it stands and do not send the same text again.
`
