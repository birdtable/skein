package ui

import "github.com/birdtable/skein/internal/kernel/reasons"

// The five words a run can end on, from the shared design system, word for
// word.
//
// Every run ends on one of these and nothing else. The closed set exists
// because skimming two hundred scheduled runs should not mean reading counts,
// and because a tool once printed `done` after a --limit run with 8,204
// photographs still to look at. A run that stopped early says so and prints
// the line to continue.
//
// Here in ui rather than in cmd because the run log keeps the word rather than
// working ok or failed out from the exit code, and the recorder that writes
// the log sits above cmd.

const (
	wordDone     = "done"
	wordNeedsYou = "needs you"
	wordStopped  = "stopped at"
	wordRefused  = "refused"
	wordFailed   = "failed"
)

// An Ending is the last thing a run prints.
//
// Built rather than printed directly, so the word and the line that goes with
// it cannot be separated: `stopped at` without the line to continue is the
// regression the closed set names, wearing the right word. Build one with the
// constructors, never as a literal, or that guarantee is gone.
type Ending struct {
	word string
	// what is the sentence after the word, in the run's own terms, with no
	// full stop.
	what string
	// next is the line to type. Required for `stopped at` and `needs you`,
	// because both of those mean "there is more, and here is how".
	next string
	// reason is the token the run's last line names, where the ending
	// knows its cause; a failure without one names its kind's.
	reason reasons.Token
}

// Done means the run did everything and nothing is waiting. A caller whose
// work was cut short by a limit downgrades it to StoppedAt: done is a promise
// that nothing is left.
func Done(what string) Ending { return Ending{word: wordDone, what: what} }

// NeedsYou means it finished, something is waiting, and here is the line.
func NeedsYou(what, next string) Ending {
	return Ending{word: wordNeedsYou, what: what, next: next}
}

// StoppedAt means it hit a limit or an interruption, can be resumed, and here
// is the line.
func StoppedAt(what, next string) Ending {
	return Ending{word: wordStopped, what: what, next: next}
}

// Refused means it did nothing, and says why.
func Refused(why string) Ending { return Ending{word: wordRefused, what: why} }

// Failed means it tried and could not.
func Failed(what string) Ending { return Ending{word: wordFailed, what: what} }

// Worded is the ending another process of this program closed on, from
// its Word, What and Next.
func Worded(word, what, next string) Ending { return Ending{word: word, what: what, next: next} }

// Because is e naming t as its cause: the token the run's last line says,
// "reason: <t> · retry: ...".
func (e Ending) Because(t reasons.Token) Ending { e.reason = t; return e }

// Reason is the token e names as its cause, "" where it names none.
func (e Ending) Reason() reasons.Token { return e.reason }

// Next is the line to type, where the ending has one.
func (e Ending) Next() string { return e.next }

// Word is the closing word, for the run log.
func (e Ending) Word() string { return e.word }

// What is the sentence beside it, for the run log.
func (e Ending) What() string { return e.what }

// Passed is set by a command whose exit code is another program's, passed
// on as it ended (a job's command, the forge program, the hook's answer to
// its runtime): no reason line follows it, since the code is not skein's.
var Passed bool //nolint:gochecknoglobals // one run's, as Ended is

// Cause is the token a failure of this run names where its ending names
// none: what a step on the way read, such as the Engine down, set by
// SetCause and cleared by a later step that got through. It speaks only
// for a run that failed; one that got where it went says nothing of it.
var Cause reasons.Token //nolint:gochecknoglobals // one run's, as Ended is

// SetCause is this run's Cause from now: t, or none where t is "".
func SetCause(t reasons.Token) { Cause = t }

// Ended is the ending this run printed, if it printed one: what the run log
// keeps, so `runs` shows the word the run ended on rather than one guessed
// from its exit code.
var Ended *Ending

// Print writes the closing word, last, after everything else, the dry run's
// footer included.
//
// The word goes in the gutter and the sentence beside it, so two hundred
// scheduled runs read as a column of five words rather than as prose.
func (e Ending) Print() {
	if e.word == "" {
		return
	}
	Ended = &e
	s := current()
	if !s.EndsBlank() {
		s.Log("")
	}
	s.Info("%s%s", s.Column(e.Paint(e.word), 11), e.what)
	if e.next != "" {
		s.Log("    %s", s.Action(e.next))
	}
}

// Paint is the word's own colour: good for done, amber for the two that wait
// on somebody, red for the two that did not get there.
func (e Ending) Paint(s string) string {
	switch e.word {
	case wordNeedsYou, wordStopped:
		return current().Attn(s)
	case wordRefused, wordFailed:
		return current().Bad(s)
	}
	return current().Good(s)
}

// PaintWord is a closing word read back from a run log, in its colour.
func PaintWord(word string) string { return Ending{word: word}.Paint(word) }

// End prints e and returns the exit code it stands for, so a command's last
// line can be `return ui.End(...)`: 0 for the three that got somewhere, 1 for
// refused and failed.
func End(e Ending) int {
	e.Print()
	if e.word == wordRefused || e.word == wordFailed {
		return 1
	}
	return 0
}
