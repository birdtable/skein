package retain

import (
	"strings"
	"testing"
)

// A span too long to hold is refused: multiplied out it would wrap to a
// negative time, which reads as "delete at once".
func TestASpanThatWouldWrapIsRefused(t *testing.T) {
	t.Parallel()
	for _, s := range []string{"300y", "2000000000d", "0d", "-1d", "d", "1w", ""} {
		if d, err := ParseSpan(s); err == nil {
			t.Errorf("ParseSpan(%q) = %s, want refused", s, d)
		}
	}
	if d, err := ParseSpan("7y"); err != nil || d != 7*Year {
		t.Errorf("ParseSpan(7y) = %s, %v", d, err)
	}
}

func TestANameNearAClassIsRefusedWithIt(t *testing.T) {
	t.Parallel()
	if err := CheckClass("redact"); err == nil || !strings.Contains(err.Error(), "Did you mean redacted?") {
		t.Errorf("CheckClass(redact) = %v", err)
	}
}
