package spec

// How a session hears a stand-down is the runtime's: the
// hook wakes an idle session with its words, and blocks a busy session's
// stop with its Reply, so nothing above the adapter names a runtime.

// A StandDownSayer is a runtime's words for a stand-down. Words of "" say
// nothing: a hook that has none tells the session nothing and leaves the
// request to be told (R9).
type StandDownSayer interface {
	// StandDownWords are what the session is told.
	StandDownWords() string
	// StandDownBlock is the answer that blocks a busy session's stop, with
	// the same words.
	StandDownBlock() Reply
}

// RuntimeStandDown is the stand-down words of the runtime called name, or
// ErrNotRegistered naming both.
func (l *Launchers) RuntimeStandDown(name string) (StandDownSayer, error) {
	return runtimeCap(l, name, "stand-down words", func(c RuntimeCaps) StandDownSayer { return c.StandDown })
}
