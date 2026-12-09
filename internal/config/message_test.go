package config

import (
	"testing"
	"time"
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
	var e Effective
	if e.MessageSpan() != DefaultMessageWindow || DefaultMessageWindow != 10*time.Minute || e.MessageStop() != DefaultMessageCeiling {
		t.Errorf("defaults: %s, %d", e.MessageSpan(), e.MessageStop())
	}
	e = Effective{MessageMax: 8, MessageWindow: "5m", MessageCeiling: 4}
	if e.MessageSpan() != 5*time.Minute || e.MessageStop() != 8 {
		t.Errorf("set: %s, %d", e.MessageSpan(), e.MessageStop())
	}
	for _, c := range []struct {
		key  string
		v    any
		fine bool
	}{
		{keyMessageWindow, "10m", true}, {keyMessageWindow, "1h", true},
		{keyMessageWindow, "0", false}, {keyMessageWindow, "never", false}, {keyMessageWindow, "soon", false},
		{keyMessageCeiling, int64(40), true}, {keyMessageCeiling, int64(0), false},
	} {
		if why := CheckSetting(c.key, c.v); (why == "") != c.fine {
			t.Errorf("%s = %v: %q", c.key, c.v, why)
		}
	}
}
