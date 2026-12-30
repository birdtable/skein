package hook

// The operator's /skein:focus and /skein:unfocus. The command is
// recorded like every typed prompt, as a turn.start whose head is the line
// as typed, or, on an expansion of skein:focus by that qualified name, the
// command's name and arguments as /skein:focus 1h. A short /focus is left as
// typed and opens nothing, since the payload does not say which plugin's it
// is. The window is read from that record (internal/talk): nothing
// here opens or closes it, and no model has to choose to run anything. What
// this adds is the answer: the hook adds one line to the agent's context,
// as UserPromptExpansion's additionalContext, which the skill tells
// the agent to say, so a length that is not one is reported back the moment
// it is typed, and an unfocus lets the held notes through at once.
//
// It prints on the expansion of the command only, which fires once for a
// typed skill, so the agent is told once. It fails open: what it cannot read
// leaves the record as it is and says so in the line.

import (
	"context"
	"fmt"

	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/talk"
)

// focusSaid prints the line for a focus or unfocus the operator typed, and
// does nothing for any other prompt.
func focusSaid(in spec.Event, d Deps) {
	c, ok := talk.Parse(in.Typed)
	if !ok {
		return
	}
	say := func(line string) { _ = d.reply(EvUserPromptExpansion, spec.Reply{Context: line}) } //nolint:errcheck // the record is written; the line is a courtesy
	if !c.Open {
		say(c.Ack(0, d.now()))
		releaseHeld(d)
		return
	}
	if d.Load == nil {
		return
	}
	p, err := d.Load(d.Env.Project)
	if err != nil {
		say(fmt.Sprintf("Focus not confirmed: skein could not read the roster (%v)", err))
		return
	}
	def, _ := p.Tree.Formation.TalkWindow()
	say(c.Ack(def, d.now()))
}

// reachedInFocus logs a message from another session that reached this
// agent while the operator is focused on it. A sender skein started
// has its SendMessage held by its own hook during a focus, by name or by
// this agent's socket, so one that arrives was sent unheld, from where no
// skein hook runs (a person's own session, another project's) or past a
// hook that failed open, or was sent before the focus began and
// delivered after it. The receiving side only sees it as it
// is handed to the agent, too late to hold, so it is logged: a with-you
// line in the ledger naming the sender. It changes nothing and fails
// silent.
func reachedInFocus(in spec.Event, d Deps) {
	from := From(in.Prompt)
	if from == "" || d.Load == nil {
		return
	}
	p, err := d.Load(d.Env.Project)
	if err != nil {
		return
	}
	w, ok := p.Tree.Formation.TalkWindow()
	if !ok {
		return
	}
	with := talk.Read(d.Dirs, d.Env.Project, d.Env.Agent, d.now(), w)
	if !with.With || with.Unread != "" {
		return
	}
	_ = ledger.Append(d.Dirs, ledger.WithYouLine(d.now(), d.Env.Project, d.Env.Agent, ledger.ReachedNote+" from "+from, //nolint:errcheck // a line lost is lost; the message reached the agent either way
		with.Reason()+", and a message arrived during the focus: sent unheld, or sent before the focus began", from))
}

// releaseHeld nudges the agent's own inbox when notes wait in it, so its
// FileChanged hook runs and delivers them now that the focus is released,
// without waiting for a watch's next round.
func releaseHeld(d Deps) {
	notes, _, err := inbox.Held(d.Dirs, d.Env.Project, d.Env.Agent)
	if err != nil {
		return
	}
	for _, n := range notes {
		if n.Hold != "" {
			_ = inbox.Kick(context.Background(), d.Dirs, d.Env.Project, d.Env.Agent, d.now()) //nolint:errcheck,forbidigo // go.concurrency.1: the inbox bounds its own wait, and a hook is no round's step; the watch's next round writes it again
			return
		}
	}
}
