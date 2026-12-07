package cmd

import (
	"github.com/birdtable/skein/internal/kernel/spec"
)

// sizeIn is the size of session's transcript for a move's plan line,
// read only when the rule asks; 0 where the runtime can't say.
func (fl *crew) sizeIn(label, session string) func() int64 {
	return func() int64 {
		if s, ok := fl.deps(nil).Runtime.(spec.Sizer); ok {
			n, _ := s.TranscriptSize(label, session)
			return n
		}
		return 0
	}
}
