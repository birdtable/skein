package cmd

import (
	"strings"
	"testing"
)

// The sessions skein did not start are said to be none only where the
// session list was read: unread, the line says unread, beside the ones a
// record told of.
//
// What it costs when this fails: a person who asks what else runs here is told
// nothing does, by a skein that could not look.
func TestStrangersUnreadAreNeverNone(t *testing.T) { //nolint:paralleltest // it swaps the process's stdout
	const none, unread, one = "no session here that skein did not start", "sessions here that skein did not start: unread", "1 session here that skein did not start"
	for _, c := range []struct {
		noList string
		others int
		asked  bool
		says   []string
	}{
		{"", 0, true, []string{none}},
		{"", 0, false, nil},
		{"", 1, false, []string{one}},
		{"timed out", 0, true, []string{unread}},
		{"timed out", 1, true, []string{unread, one}},
	} {
		r := StatusReport{NoList: c.noList, Others: make([]OtherSession, c.others)}
		out, _ := capture(t, func() int { printStrangers(r, StatusOptions{Others: c.asked}); return 0 })
		for _, line := range []string{none, unread, one} {
			want := false
			for _, s := range c.says {
				want = want || s == line
			}
			if strings.Contains(out, line) != want {
				t.Errorf("list %q, %d others, asked %t: says %q: %t, want %t\n%s", c.noList, c.others, c.asked, line, !want, want, out)
			}
		}
	}
}
