package clock

import (
	"bytes"
	"testing"
	"time"
)

// Every line a stamped writer passes starts with the time in UTC with a Z,
// a line written in pieces once, and lines written together each their own.
//
// What it costs when this fails: a fault in the Engine's log or a crash log
// can be dated only by the file's mtime, and what came before the Engine
// went down cannot be told from what came after.
func TestAStampedWriterDatesEachLineOnce(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 11, 23, 28, 15, 0, time.FixedZone("cet", 3600))
	var buf bytes.Buffer
	w := NewStamped(&buf, func() time.Time { at = at.Add(time.Second); return at })
	for _, p := range []string{"one\ntw", "o", " 2\n", "three\n\nfour"} {
		if n, err := w.Write([]byte(p)); err != nil || n != len(p) {
			t.Fatalf("Write(%q) = %d, %v", p, n, err)
		}
	}
	want := "2026-12-11T22:28:16Z one\n" +
		"2026-12-11T22:28:17Z two 2\n" +
		"2026-12-11T22:28:18Z three\n" +
		"2026-12-11T22:28:19Z \n" +
		"2026-12-11T22:28:20Z four"
	if got := buf.String(); got != want {
		t.Errorf("got\n%q\nwant\n%q", got, want)
	}
}
