package hook

// PickupSkill is the plugin's pickup skill. A fresh agent spent 23 to
// 84 seconds re-reading its role card, the phase and the run log before it
// touched a ticket, and the brief already carries the phase and the log, and the
// card's summary and path (the card's rules are not in it). The brief
// names the skill on every start and resume. The skill says to take the
// brief as given, go to the ticket, and fetch only what the brief marks
// unread. Its commands hold no brace, cd, && or semicolon.
const PickupSkill = `---
name: pickup
description: Start fast: take skein's brief as given, go straight to your ticket, fetch only what the brief marks unread.
---

skein's brief, above, is the phase, your role's summary and the path of its card, who you
answer to, where you work, the run log and your last NOW line. The phase, the run log and the
NOW line were read for you; the card was not: the brief carries its path, not its rules. Do
this, in order:

1. Do not read the phase or the run log again. Do not list your worktree to find where you
   are: the brief says. Read your role card, and anything your kind or project instructions
   name as required reading, once, when you start and after a compaction: those say what to
   read, and this skill never overrules them.
2. Go to your ticket. It is in your first prompt, or in your last NOW line (the brief's
   "left off"). If it is an issue, read it once, in two calls: ` + "`gh issue view <number>`" + ` for what it
   asks, then ` + "`gh issue view <number> --comments`" + `, which prints the comments alone.
3. Fetch only what the brief marks ` + "`unread:`" + `: the one field, and nothing the brief did
   not mark. If a field says unread, say so to your lead once and carry on with what you have.
4. On a resume, check only what moved since you stopped: ` + "`git fetch`" + `, and the ticket's
   new comments. Your last NOW line is where you were; do not rebuild it from the log.
5. Take the first step on the ticket. Questions go to your lead, as the brief says.

While you wait on a hosted run or a pull request, ask GitHub every 3 minutes or slower, with
one call: every agent on this login shares one hourly limit.
`
