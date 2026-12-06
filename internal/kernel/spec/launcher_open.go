package spec

// Opener is the Launcher's role for opening a session (Open): the
// command a person runs to reach a session a launcher holds.
type Opener interface {
	// Open is the command that reaches h in the person's own terminal, and
	// false for a handle this launcher does not hold or cannot name a
	// command for. It runs nothing: the person runs it.
	Open(h Handle) (Command, bool)
}

// A Target is a session a person wants to open, as skein knows it: the
// launcher's handle where one is held, and what the runtime's list says.
type Target struct {
	Project, Agent string
	Handle         *Handle
	// ShortID is the id claude attach takes, for a background session.
	ShortID string
	// ConfigDir is the CLAUDE_CONFIG_DIR the session runs in, "" for the
	// default home: an opener must run in it, or the session is not found.
	ConfigDir string
	// Live is whether the session's process runs.
	Live bool
}

// A TargetOpener opens a session from what skein knows of it beside a
// launcher's handle: the runtime's own, such as claude attach for a
// background session. It builds a Command as argv, never a shell
// string, and runs nothing.
type TargetOpener interface {
	Name() string
	// Open is the command for t, and false when this opener does not hold
	// it.
	Open(t Target) (Command, bool)
}

// Openers are the TargetOpeners a runtime has, in the order they are asked.
type Openers []TargetOpener

// First is who opens t and its command. A live session with a launcher's
// handle is asked of the launcher that holds it, through held (the Mux),
// and named for it; otherwise, or where that launcher names no
// command, the first of r that holds t. held may be nil.
func First(held Opener, r Openers, t Target) (string, Command, bool) {
	if held != nil && t.Live && t.Handle != nil {
		if c, ok := held.Open(*t.Handle); ok {
			return t.Handle.Launcher, c, true
		}
	}
	for _, o := range r {
		if c, ok := o.Open(t); ok {
			return o.Name(), c, true
		}
	}
	return "", Command{}, false
}
