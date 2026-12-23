package names

// WordStatus is where one of skein's words stands.
type WordStatus string

// A word is free to use, for the code alone, or gone. A repo test refuses
// the last two in what people read.
const (
	Keep     WordStatus = "keep"
	Internal WordStatus = "internal only"
	Retired  WordStatus = "retired"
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
func Words() []Word {
	return []Word{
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
	}
}
