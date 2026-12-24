// Package ending is skein's one table of endings (#3453): the kinds a
// command ends on, each named by the word it closes on, with its exit code,
// given to go-run/exit as they are. A script branches on the code and a
// person reads the word. Kernel, so the surface, the plan and the guards
// name a kind the same way.
package ending

import (
	"slices"
	"strconv"
	"strings"

	"github.com/birdtable/go-run/exit"
)

// The kinds.
const (
	Done      = "done"
	NeedsYou  = "needs you"
	StoppedAt = "stopped at"
	Failed    = "failed"
	Usage     = "usage"
	Busy      = "busy"
	NotReady  = "not ready"
	Refused   = "refused"
	Declined  = "declined"
)

// Kinds is each kind with its word and its code. A code says what a script
// can do next:
//
//	0  the run did what it could: done, needs you, stopped at
//	1  failed: it tried and could not, or found what does not pass
//	2  usage: the command line is wrong
//	3  busy: another run holds what this one needs
//	4  not ready: something must be read or set up first
//	5  refused: a guardrail held, or what was asked for is not on this
//	   machine
//	6  declined: no skein command ends on it (a no at a question ends
//	   done, with nothing changed); go-console's session needs the kind
func Kinds() []exit.Kind {
	return []exit.Kind{
		{Name: Done, Word: Done, Code: 0},
		{Name: NeedsYou, Word: NeedsYou, Code: 0},
		{Name: StoppedAt, Word: StoppedAt, Code: 0},
		{Name: Failed, Word: Failed, Code: 1},
		{Name: Usage, Word: Usage, Code: 2},
		{Name: Busy, Word: Busy, Code: 3},
		{Name: NotReady, Word: NotReady, Code: 4},
		{Name: Refused, Word: Refused, Code: 5},
		{Name: Declined, Word: Declined, Code: 6},
	}
}

// Table is Kinds checked by exit.New. A table it refused is the zero Table,
// whose every ending is code 1, never a done nobody promised;
// TestSkeinsEndingsAreOneTable keeps it from being refused.
func Table() exit.Table {
	t, err := exit.New(Kinds()...)
	if err != nil {
		return exit.Table{}
	}
	return t
}

// Code is the exit code of an ending of kind.
func Code(kind string) int { return Table().End(kind, "", "").Code() }

// As is kind's code where printed is a failure, and 0 where it is not: a
// command prints its ending, which returns 0 or 1, and returns its kind's
// code in place of the 1.
func As(kind string, printed int) int {
	if printed == 0 {
		return 0
	}
	return Code(kind)
}

// KindOf is the kind a code carried as a number ends on, as a plan action
// carries its code: the first kind in the table with that code, done for 0,
// or "" for a code the table does not hold.
func KindOf(code int) string {
	for _, k := range Kinds() {
		if k.Code == code {
			return k.Name
		}
	}
	return ""
}

// Told is an ending as a --json answer carries it, under the key "ending":
// the word the run closes on and its exit code.
type Told struct {
	Word string `json:"word"`
	Code int    `json:"code"`
}

// Tell is the ending a run that exits with code carries.
func Tell(code int) Told { return Told{Word: KindOf(code), Code: code} }

// Meaning is what an ending of kind tells a script, in docs/exit-codes.md's
// words, or "" for a kind the table does not hold.
func Meaning(kind string) string {
	switch kind {
	case Done:
		return "it did what was asked, or there was nothing to do"
	case NeedsYou:
		return "it finished, and something waits for a person: what it said last, or the line it printed"
	case StoppedAt:
		return "it hit a limit or an interruption, can be resumed, and printed the line that does"
	case Failed:
		return "it tried and could not, a reading could not be taken, or what it checked does not pass"
	case Usage:
		return "the command line is wrong: a typo, a flag, an argument, a name the roster does not declare"
	case Busy:
		return "another run holds what this one needs, such as a round holding the fleet's turn in the Engine"
	case NotReady:
		return "something must be set up first: a roster or machine.toml that won't load, an access, a workspace"
	case Refused:
		return "a guardrail held, or what was asked for is not this run's to do"
	case Declined:
		return "no skein command ends on it: go-console's session needs the kind"
	}
	return ""
}

// Ends is the kinds a skein command ends on, in the table's order: Kinds
// without declined, which only go-console's session needs.
func Ends() []exit.Kind {
	return slices.DeleteFunc(Kinds(), func(k exit.Kind) bool { return k.Name == Declined })
}

// Summary is the codes as skein's help prints them, each code once, on lines
// help has room for: "0 done (queued too: it starts by itself) · ...".
func Summary() string {
	var parts []string
	last := -1
	for _, k := range Ends() {
		if k.Code == last {
			continue
		}
		words := k.Word // help says more of some than a kind's own word
		switch k.Code {
		case 0:
			words = Done + " (queued too: it starts by itself)"
		case 1:
			words = Failed + ", or a reading not taken"
		case 4:
			words = "not ready, the\nEngine among it"
		case 5:
			words = Refused + ", nothing touched"
		}
		parts = append(parts, strconv.Itoa(k.Code)+" "+words)
		last = k.Code
	}
	return strings.Replace(strings.Join(parts, " · "), " · 1 ", " ·\n1 ", 1)
}
