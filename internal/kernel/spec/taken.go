package spec

import (
	"fmt"
	"time"
)

// The refusals of a write whose place is taken: each says the row that is
// there, so who sent it can decide over that one without asking again.

// A BindingTaken is the refusal of a binding's move to an agent that has one,
// Held. It is an ErrRefusedRow.
type BindingTaken struct{ Held Binding }

func (e *BindingTaken) Error() string {
	return fmt.Sprintf("%v: %s has a binding already", ErrRefusedRow, e.Held.Agent)
}

func (*BindingTaken) Unwrap() error { return ErrRefusedRow }

// A ConfigsTaken is the refusal of a move of configs to an agent that has
// some. Held is the latest of them, without its body: Config reads that. It
// is an ErrRefusedRow.
type ConfigsTaken struct{ Held ConfigRow }

func (e *ConfigsTaken) Error() string {
	return fmt.Sprintf("%v: %s has configs already", ErrRefusedRow, e.Held.Agent)
}

func (*ConfigsTaken) Unwrap() error { return ErrRefusedRow }

// A NoticeTaken is the refusal of a second notice on one key: Held is the one
// there. It is an ErrNoticeExists.
type NoticeTaken struct{ Held Notice }

func (e *NoticeTaken) Error() string {
	return fmt.Sprintf("%v: %s step %d to %s on %s", ErrNoticeExists, e.Held.Ask, e.Held.Step, e.Held.To, e.Held.Channel)
}

func (*NoticeTaken) Unwrap() error { return ErrNoticeExists }

// An AskAnswer is the answer an ask has: By gave it at At, and Opinion is the
// agent whose opinion it took, "" for none. Its text is kept by digest alone.
type AskAnswer struct {
	Ask, By, Opinion string
	At               time.Time
}

// A NoteKept is what became of a note put in an agent's inbox. Stands is the
// answer its ask had already, nil where the note decides no ask or decided
// this one: the note is held all the same, and decides nothing.
type NoteKept struct{ Stands *AskAnswer }

// A DecisionInTheWay is the refusal to turn an allow into a deny where the
// decision ID says Outcome instead, "" where none has that id.
type DecisionInTheWay struct{ ID, Outcome string }

func (e *DecisionInTheWay) Error() string {
	if e.Outcome == "" {
		return fmt.Sprintf("no decision %s is kept", e.ID)
	}
	return fmt.Sprintf("the decision %s says %s, not %s", e.ID, e.Outcome, DecisionAllow)
}
