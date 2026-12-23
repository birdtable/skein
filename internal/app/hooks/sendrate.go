package hooks

// skein send meets the note limit a SendMessage meets (guard.Rate), on the
// same count: by sender and receiver, whichever way each note went, so an
// agent that sends by the command is not let past what the tool holds it to.

import (
	"context"
	"fmt"
	"time"
	"unicode/utf8"

	"github.com/birdtable/skein/internal/domain/guard"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A SendRate is one skein send's ask of the note limit: From's note to To,
// with From's limits read from Tree. A DryRun counts nothing, since the
// count records the send.
type SendRate struct {
	Project, From, To string
	Tree              *roster.Tree
	At                time.Time
	Sends             spec.SendLog
	DryRun            bool
}

// A RateVerdict is what the note limit makes of a send. Refused is the
// ceiling met: nothing is posted. Held is past the limit: the note is
// posted and wakes nothing, and the fleet's next delivery takes it with the
// others waiting. Said is what the command says of it: why it is held, or
// that the count could not be read and the note goes as sent (R9). All
// empty, the note goes as sent.
type RateVerdict struct {
	Refused, Said string
	Held          bool
}

// Count counts s's note against its sender's limit, and records it where it
// is under the ceiling, in one step (spec.SendLog). A person's note is not
// counted: the limit holds an agent's sends.
func (s SendRate) Count(ctx context.Context) RateVerdict {
	if s.DryRun || s.From == "" || s.From == formation.Operator || s.To == "" {
		return RateVerdict{}
	}
	e := roster.Effective{}
	if s.Tree != nil {
		if r, err := s.Tree.Resolve(s.From); err == nil {
			e = r
		}
	}
	in := guard.RateInput{To: s.To, Limit: e.MessageLimit(), Ceiling: e.MessageStop(), Window: e.MessageSpan()}
	in.CountErr = errNoSends
	if s.Sends != nil {
		in.Count, in.CountErr = s.Sends.CountSend(ctx, spec.SendCount{Project: s.Project, Agent: s.From, To: s.To, At: s.At, Window: in.Window, Limit: in.Ceiling})
	}
	dec := guard.Rate(in)
	switch {
	case in.CountErr != nil:
		return RateVerdict{Said: dec.Reason}
	case dec.Digest:
		return RateVerdict{Held: true, Said: "held for " + s.To + ": you are past message_max to it in the window, so this waits in its inbox and wakes nothing, and skein delivers it with the others at its next delivery. Nothing is lost; still, " + dec.Reason}
	case dec.Deny:
		return RateVerdict{Refused: dec.Reason + " Nothing was posted: " + names.Expand(names.Tool+" {send} "+s.To+" --held") + " lists what of yours is held for it."}
	}
	return RateVerdict{}
}

// heldBySend is the ledger's words for a skein agent send held past message_max.
const heldBySend = "held from skein agent send past message_max, with the others in the inbox"

// KeptHeld writes, where v held the note of text, the ledger's line for it,
// what a running watch reads, as a held SendMessage's; it says whether v held
// it, so the command wakes nothing. The line is the record: a note posted
// without it is still delivered by the fleet's next round.
func (s SendRate) KeptHeld(ctx context.Context, d paths.Dirs, v RateVerdict, text, ticket string) bool {
	if !v.Held {
		return false
	}
	_ = ledger.AppendContext(ctx, d, ledger.Line{At: s.At, Project: s.Project, Agent: s.To, Action: ledger.Sent, //nolint:errcheck // the note is posted; a round reads the inbox
		Reason: fmt.Sprintf("a note from %s, %d characters, %s", s.From, utf8.RuneCountInString(text), heldBySend), By: s.From, Ticket: ticket})
	return true
}
