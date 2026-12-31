package spec

import "fmt"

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
