package ui

import (
	"sync/atomic"

	look "github.com/birdtable/go-console/ui"

	"github.com/birdtable/skein/internal/kernel/reasons"
)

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

// TryAgain is Failed with the line that tries it again.
func TryAgain(what, line string) Ending {
	return Ending{word: wordFailed, what: what, next: "try again: " + line}
}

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
var Passed atomic.Bool //nolint:gochecknoglobals // one run's, as Ended is

// Cause is the token of a run that ended on no Ending: one Die printed, or
// one that said its failure another way. The command sets it as it returns,
// never on the way, so a step it went on past is not named for the failure.
var Cause Word[reasons.Token] //nolint:gochecknoglobals // one run's, as Ended is

// A Word is one of a run's words, read and set whole, since a worker's
// rounds and Commands may each set it.
type Word[T ~string] struct{ v atomic.Pointer[T] }

// Store sets w to v.
func (w *Word[T]) Store(v T) { w.v.Store(&v) }

// Load is what w was last set to, "" where it never was.
func (w *Word[T]) Load() T {
	if v := w.v.Load(); v != nil {
		return *v
	}
	return ""
}

// Fresh clears what a run says of itself, for the next one: its ending, its
// failure and cause, and what its verb came to.
func Fresh() {
	Ended.Store(nil)
	Died.Store(nil)
	Cause.Store("")
	Passed.Store(false)
	Fleet.Store("")
	Agent.Store("")
	Detailed.Store(nil)
	SwapOutcomes(nil)
}

// Ended is the ending this run printed, if it printed one: what the run log
// keeps, so `runs` shows the word the run ended on rather than one guessed
// from its exit code. Any goroutine may print one, so it is read and set
// whole.
var Ended atomic.Pointer[Ending] //nolint:gochecknoglobals // what this run ended on, for the run log

// Print writes the closing word, last, after everything else, the dry run's
// footer included.
//
// The word goes in the gutter and the sentence beside it, so two hundred
// scheduled runs read as a column of five words rather than as prose.
func (e Ending) Print() { e.printOn(current()) }

// printOn is Print through s.
func (e Ending) printOn(s *look.Session) {
	if e.word == "" {
		return
	}
	Ended.Store(&e)
	if !s.EndsBlank() {
		s.Log("")
	}
	s.Info("%s%s", s.Column(e.paintOn(s, e.word), 11), e.what)
	if e.next != "" {
		s.Log("    %s", s.Action(e.next))
	}
}

// Paint is the word's own colour: good for done, amber for the two that wait
// on somebody, red for the two that did not get there.
func (e Ending) Paint(s string) string { return e.paintOn(current(), s) }

// paintOn is Paint in s's colours.
func (e Ending) paintOn(s *look.Session, text string) string {
	switch e.word {
	case wordNeedsYou, wordStopped:
		return s.Attn(text)
	case wordRefused, wordFailed:
		return s.Bad(text)
	}
	return s.Good(text)
}

// PaintWord is a closing word read back from a run log, in its colour.
func PaintWord(word string) string { return Ending{word: word}.Paint(word) }

// End prints e and returns the exit code it stands for, so a command's last
// line can be `return ui.End(...)`: 0 for the three that got somewhere, 1 for
// refused and failed.
func End(e Ending) int {
	said := e
	if f := reword.Load(); f != nil {
		said = (*f)(e)
	}
	said.printOn(current())
	return e.code()
}

// reword is what End's words go through, where a run set it (Rewording).
var reword atomic.Pointer[func(Ending) Ending] //nolint:gochecknoglobals // the one run's, as Ended is

// Rewording is run with each ending End prints in it said as f gives it. The
// exit code stays the ending's own: only the words are f's. Inside another's
// run, that one rewords what f gives.
func Rewording(f func(Ending) Ending, run func() int) int {
	was := reword.Load()
	both := f
	if was != nil {
		both = func(e Ending) Ending { return (*was)(f(e)) }
	}
	reword.Store(&both)
	defer reword.Store(was)
	return run()
}

// Short is whether e did not get there: refused or failed.
func (e Ending) Short() bool { return e.word == wordRefused || e.word == wordFailed }

// code is the exit code e stands for.
func (e Ending) code() int {
	if e.Short() {
		return 1
	}
	return 0
}

// EndOn is End through s, a fleet's own session.
func EndOn(s *look.Session, e Ending) int {
	e.printOn(s)
	return e.code()
}
