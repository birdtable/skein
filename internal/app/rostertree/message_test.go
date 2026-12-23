package rostertree

import (
	"testing"
	"time"

	domainroster "github.com/birdtable/skein/internal/domain/roster"
)

// message_window and message_ceiling are settings with today's numbers as
// their defaults, and check refuses a window that is no time and a ceiling
// that is not a count. A ceiling under message_max is read as message_max, so
// no message past the limit is refused that the limit lets into the inbox.
//
// What it costs when this fails: a roster that sets either is taken without a
// word and the guard counts over nothing, or a loop is never stopped.
func TestTheMessageWindowAndCeilingAreSettings(t *testing.T) {
	t.Parallel()
	var e domainroster.Effective
	if e.MessageSpan() != domainroster.DefaultMessageWindow || domainroster.DefaultMessageWindow != 10*time.Minute || e.MessageStop() != domainroster.DefaultMessageCeiling {
		t.Errorf("defaults: %s, %d", e.MessageSpan(), e.MessageStop())
	}
	e = domainroster.Effective{MessageMax: 8, MessageWindow: "5m", MessageCeiling: 4}
	if e.MessageSpan() != 5*time.Minute || e.MessageStop() != 8 {
		t.Errorf("set: %s, %d", e.MessageSpan(), e.MessageStop())
	}
	for _, c := range []struct {
		key  string
		v    any
		fine bool
	}{
		{"message_window", "10m", true}, {"message_window", "1h", true},
		{"message_window", "0", false}, {"message_window", "never", false}, {"message_window", "soon", false},
		{"message_ceiling", int64(40), true}, {"message_ceiling", int64(0), false},
	} {
		if why := domainroster.CheckSetting(c.key, c.v); (why == "") != c.fine {
			t.Errorf("%s = %v: %q", c.key, c.v, why)
		}
	}
}
