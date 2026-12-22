package hook

// DispatchSkill is the plugin's dispatch skill: a lead hands a ticket to an
// agent in one step. The message is the ticket's url, so the dispatch
// carries no report (skein send holds a message to 1,000 characters by
// design). skein send --apply starts or resumes the agent with the url as its first prompt, and a dispatch
// never waits for the agent's lead. It names no brace, cd, && or
// semicolon, so Claude asks a person about none of it. It names no
// tracker and no forge: where tickets live is the project's to say.
const DispatchSkill = `---
name: dispatch
description: Hand a ticket to one of your agents in one step: find or open its issue, send the issue's url, log the dispatch.
---

Hand the ticket to the agent named, and nothing more. Do this, in order:

1. Make sure the work is an issue with a url the agent can open. Your project's instructions or
   your role card say where issues live and how one is found or opened. Look for an open one
   first. The issue holds the brief (what, for whom, the test) and the message carries only its url.
2. Send the url to the agent: ` + "`skein send <agent> <issue url> --apply`" + `. Without --apply it
   only shows what it would do. skein starts the agent, or resumes it, with the url as its first
   prompt, and does not wait for the agent's lead. It stays within your team: an agent outside
   it is refused, and the refusal says so.
3. Write one line in your team's run log: ` + "`DISPATCH (<your name>): <agent> <- <issue url>`" + `.
   Cite only facts that cannot move: an issue url, a ticket, a sha.
4. Say who got which issue, and carry on. Do not wait for the agent: it reports to you when the
   work is ready.

If skein send says the agent is queued (the cap, the machine or the account), say so and
carry on: the start happens when the room is there. If it refuses, report the refusal
as it stands and do not send the same text again.
`
