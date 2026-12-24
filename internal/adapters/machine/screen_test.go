package machine

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/go-proc/screen"
)

// Each answer of go-proc's is the guard's as it stands: yes, no, or unread
// with why, one apart from the other. An unread one is never "not locked" or
// "no input", with no reason given too (R5).
//
// What it costs when this fails: the GUI guard lets an agent type into a
// locked screen or under a person's hands, because a reading it never had
// looked like a free screen.
func TestScreenKeepsAnUnreadAnswerUnread(t *testing.T) {
	t.Parallel()
	why := errors.New("no console session")
	for _, tc := range []struct {
		name          string
		r             screen.Reading
		locked, input string
		unread        []string
	}{
		{"locked, no input", screen.Reading{Locked: screen.Yes, Input: screen.No}, "yes", "no", nil},
		{"free, in use", screen.Reading{Locked: screen.No, Input: screen.Yes}, "no", "yes", nil},
		{"the lock unread", screen.Reading{LockedErr: why, Input: screen.Yes}, "unread", "yes", []string{"the lock: no console session"}},
		{"the input unread", screen.Reading{Locked: screen.Yes, InputErr: why}, "yes", "unread", []string{"the input: no console session"}},
		{"nothing said", screen.Reading{}, "unread", "unread", []string{"the lock: not known", "the input: not known"}},
	} {
		s := screenOf(tc.r)
		if said(s.Locked) != tc.locked || said(s.Input) != tc.input || !slices.Equal(s.Unread, tc.unread) {
			t.Errorf("%s: locked %s, input %s, unread %q", tc.name, said(s.Locked), said(s.Input), s.Unread)
		}
	}
	if s := Screen(time.Minute); s.Locked != nil || s.Input != nil || len(s.Unread) != 2 {
		t.Errorf("under go test the machine's own screen was read: %+v", s)
	}
}

// said is an answer in a word.
func said(b *bool) string {
	switch {
	case b == nil:
		return "unread"
	case *b:
		return "yes"
	}
	return "no"
}
