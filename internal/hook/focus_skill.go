package hook

// FocusSkill and UnfocusSkill are the plugin's focus skills. The
// operator types /skein:focus, or /skein:focus 1h, in an agent's session to
// have the fleet leave it alone: skein holds other agents' notes, parks and
// stops to it until the time is up or /skein:unfocus is typed.
//
// The skills do not open anything. The window is read from the typed command
// itself, which the prompt hook records (focus.go), so it opens whether or
// not the agent does as the skill says. They are for the operator only
// (disable-model-invocation): an agent that ran one by choice would record
// no typed command and open nothing, and would only suggest it could. The
// text tells the agent to say the one line the hook added, and holds no
// command, brace, cd or chain.
const FocusSkill = `---
name: focus
description: Focus on the operator for a while: skein holds other agents' notes, pauses and stops to you. Optional length, like 30m or 1h.
argument-hint: "[length, like 30m or 1h]"
disable-model-invocation: true
---

The operator typed this to have you stay with them. skein recorded it when they typed it, and
its hook added one line about it to your context, starting "Focused on you until" or
"Focus not set". Run no command: skein holds the focus itself.

Reply with that line, word for word, and nothing else. If the line says "Focus not set", it
says why (a length that is not one, or too long): that is the whole reply, and nothing is held.
If you can find no such line, the operator may have typed the short /focus, which skein does not
take as its own: say that skein gave no line, so the focus is not set, and that /skein:focus with
an optional length, like /skein:focus 1h, sets it.
`

// UnfocusSkill is the skill for /skein:unfocus, which ends a focus before
// its time is up. The notes held meanwhile are delivered at once.
const UnfocusSkill = `---
name: unfocus
description: End the focus on the operator: skein delivers what it held for you and treats you as any agent again.
disable-model-invocation: true
---

The operator typed this to end the focus on them. skein recorded it when they typed it, and
its hook added the line "Focus released" to your context. Run no command: notes skein held
for you are delivered by skein, and reach you after this reply.

Reply with "Focus released", and nothing else. If you can find no such line, the operator may
have typed the short /unfocus, which skein does not take as its own: say that skein gave no line,
so the focus is not released, and that /skein:unfocus releases it.
`
