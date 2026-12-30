package names

import (
	"regexp"
	"slices"
	"strings"
)

// WordStatus is where one of skein's words stands.
type WordStatus string

// A word is free to use, for the code alone, gone, or still said in some places
// and by no command's help. A repo test refuses Internal and Retired in what
// people read, and a test of the command tree refuses OffHelp in the help too.
const (
	Keep     WordStatus = "keep"
	Internal WordStatus = "internal only"
	Retired  WordStatus = "retired"
	OffHelp  WordStatus = "not in the help"
)

// Word is one of skein's words and its status.
type Word struct {
	Text   string
	Status WordStatus
}

// Words is the one list of skein's words. It holds what is true of this
// commit: a word still in use that is due to go is not on it yet. A command,
// a flag or a key that was renamed is a row of kernel/retired, not a word here.
//
// Project, worker, formation and daemon are not here alone, since each has a
// right use a person reads: Superset's and Claude's projects, Claude's worker
// request, skein's tagline, Docker's daemon. The phrases that said them of a
// fleet or the Engine are.
//
// The first rows are the words a person learns, which stay.
//
// Held, down and watch have a right use as well: a note is held until it is
// delivered, the Engine is down where nobody stopped it, and a file is watched.
// So the first two are kept, and the phrases that said them, or watch, of a
// stopped agent or of the Engine's rounds are listed. Ledger is what the code
// calls the history a person reads.
func Words() []Word {
	return []Word{
		{"fleet", Keep},
		{"Engine", Keep},
		{"cap", Keep},
		{"share", Keep},
		{"slot", Keep},
		{"stand down", Keep},
		{"controller", Retired},
		{"runner mode", Retired},
		{"desktop server", Retired},
		{"overview app", Retired},
		{"one binary, three modes", Retired},
		{"on call", Retired}, // on-call too, which no name in the code may be
		{"the view", Retired},
		{"seat", Retired},
		{"formation file", Internal},
		{"Engine's worker", Internal},
		{"fleet's worker", Internal},
		{"registry of projects", Retired},
		{"project registry", Retired},
		{"registered project", Retired},
		{"the project's cap", Retired},
		{"the project's home", Retired},
		{"the project's room", Retired},
		{"running watch", Retired},
		{"held", Keep},
		{"down", Keep},
		{"ledger", OffHelp},
		{"the watch", Retired},
		{"a watch", Retired},
		{"held down", Retired},
		{"held off", Retired},
		{"stays down", Retired},
	}
}

// Said matches each word of the list with one of the given statuses: in any
// case, plural or not, and across a wrapped line.
func Said(statuses ...WordStatus) *regexp.Regexp {
	var alts []string
	for _, w := range Words() {
		if !slices.Contains(statuses, w.Status) {
			continue
		}
		parts := strings.Fields(w.Text)
		for i, p := range parts {
			parts[i] = regexp.QuoteMeta(p)
		}
		alts = append(alts, strings.Join(parts, `[\s-]+`))
	}
	return regexp.MustCompile(`(?i)\b(?:` + strings.Join(alts, "|") + `)s?\b`)
}
