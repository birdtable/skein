package ssh

import (
	"bytes"
	"os/exec"
	"strings"
	"testing"
)

// FuzzQuote: whatever two words skein quotes into a remote line, a real
// POSIX shell reads that line back as exactly those two words, no change
// and no extra word. The shell is /bin/sh and printf, run here and never
// ssh, so the fuzz needs no network and no remote machine.
//
// What it costs when this fails: a name or a format with a quote in it
// reaches the remote tmux as two words, or as another word, and the
// session is made under the wrong name.
func FuzzQuote(f *testing.F) {
	for _, s := range [][2]string{
		{"plain", "=acme_hub"},
		{"it's", `a"b`},
		{"$(touch /tmp/x)", "`id`"},
		{"line one\nline two", "tab\there"},
		{"-n", "--"},
		{"", " "},
		{`\`, `'\''`},
		{"#{pane_id} #S", "a;b|c&d>e<f*g?h[i]~j!k"},
		{"\x01\x7f\xff\xfe bytes", "é日本"},
	} {
		f.Add(s[0], s[1])
	}
	f.Fuzz(func(t *testing.T, a, b string) {
		if strings.ContainsRune(a, 0) || strings.ContainsRune(b, 0) {
			return // a NUL cannot be in a shell word
		}
		line := Line([]string{"printf", `%s\0`, a, b})
		out, err := exec.CommandContext(t.Context(), "/bin/sh", "-c", line).Output() //nolint:gosec // the line is the quoting under test, read by /bin/sh and never ssh
		if err != nil {
			t.Fatalf("sh -c %q: %v", line, err)
		}
		if want := a + "\x00" + b + "\x00"; !bytes.Equal(out, []byte(want)) {
			t.Fatalf("sh -c %q read back %q, want %q", line, out, want)
		}
	})
}
