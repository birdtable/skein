package hook

// DispatchSkill is the plugin's dispatch skill: a lead hands a ticket to an
// agent in one step. Where tickets live and the commands that find or open
// one are the team's own, on its cards; the message is the ticket's address,
// so the dispatch carries no report (skein send holds a message to 1,000
// characters by design). skein agent send starts or
// resumes the agent with the address as its first prompt, and a dispatch
// never waits for the agent's lead. It names no brace, cd, && or
// semicolon, so Claude asks a person about none of it.
const DispatchSkill = `---
name: dispatch
description: Hand a ticket to one of your agents in one step: find or open the ticket, send its address, log the dispatch.
---

Hand the ticket to the agent named, and nothing more. Do this, in order:

1. Make sure the work has a ticket. Your role card says where tickets live and how to find
   or open one. The ticket holds the brief; the message carries only its address.
2. Send the address to the agent: ` + "`skein agent send <agent> <ticket> --apply`" + `. With --dry-run in
   place of --apply it only shows what it would do. skein starts the agent, or resumes it, with the address as its first
   prompt, and does not wait for the agent's lead. It stays within your team: an agent outside
   it is refused, and the refusal says so.
3. Write one line in your team's run log: ` + "`DISPATCH (<your name>): <agent> <- <ticket>`" + `.
   Cite only facts that cannot move: a ticket, a sha.
4. Say who got which ticket, and carry on. Do not wait for the agent: it reports to you when the
   work is ready.

If skein agent send says the agent is queued (the cap, the machine or the account), say so and
carry on: the start happens when the room is there. If it refuses, report the refusal
as it stands and do not send the same text again.
`
