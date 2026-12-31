package machine

// The screen as go-proc reads it, for the GUI guard: whether the console
// session is locked and whether a person used a key or the pointer within a
// time. It starts no program. What a system does not say is unread, with why,
// never "not locked" or "no input" (R5): the guard then does not hold on it
// and records why (R9).

import (
	"errors"
	"testing"
	"time"

	"github.com/birdtable/go-proc/screen"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Screen is the screen now, its input within within. Under go test it reads
// nothing, so a test never reads the machine's screen.
func Screen(within time.Duration) spec.Screen {
	if testing.Testing() {
		err := errors.New("under go test, the screen is read only through a fake")
		return screenOf(screen.Reading{LockedErr: err, InputErr: err})
	}
	return screenOf(screen.Read(within))
}

// screenOf is r as the guard takes it.
func screenOf(r screen.Reading) spec.Screen {
	var s spec.Screen
	answer := func(what string, a screen.Answer, err error) *bool {
		switch a {
		case screen.Yes, screen.No:
			yes := a == screen.Yes
			return &yes
		case screen.Unread:
		}
		if err == nil {
			err = errors.New("not known")
		}
		s.Unread = append(s.Unread, what+": "+err.Error())
		return nil
	}
	s.Locked = answer("the lock", r.Locked, r.LockedErr)
	s.Input = answer("the input", r.Input, r.InputErr)
	return s
}
