package redact

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
)

// 7.8, R6: an edge's target is a host or a path's digest, never a full
// URL or path. A URL's query and a token in it are not kept, nor its
// path, nor a person's home folder; a loopback address is kept as it is.
//
// What it costs when this fails: a token in a URL, or the name of a
// person's home folder, is written into the record for good.
func TestTarget(t *testing.T) {
	sum := func(s string) string {
		h := sha256.Sum256([]byte(s))
		return "sha256:" + hex.EncodeToString(h[:])
	}
	for _, c := range []struct{ in, want string }{
		{"https://example.com/a/b?token=x", "example.com"},
		{"https://ann:secret@Example.COM:8443/a#frag", "example.com"},
		{"http://localhost:3000/x", "localhost"},
		{"http://[::1]:8080/x", "::1"},
		{"/Users/someone/p/file", sum("/Users/someone/p/file")},
		{"~/p/file", sum("~/p/file")},
		{"internal/x/file.go", sum("internal/x/file.go")},
		{"file:///Users/someone/p/file", sum("file:///Users/someone/p/file")},
		{"127.0.0.1", "127.0.0.1"},
		{"127.0.0.1:8080", "127.0.0.1"},
		{"localhost:3000", "localhost"},
		{"[::1]:8080", "::1"},
		{"::1", "::1"},
		{"ann@box.example.com", sum("ann@box.example.com")},
		{"box.example.com", "box.example.com"},
		{"  example.com  ", "example.com"},
		{"", ""},
	} {
		got := Target(c.in)
		if got != c.want {
			t.Errorf("Target(%q) = %q, want %q", c.in, got, c.want)
		}
		if strings.Contains(got, "token") || strings.Contains(got, "ann") || strings.Contains(got, "secret") {
			t.Errorf("Target(%q) = %q keeps what it must not", c.in, got)
		}
	}
}
