//go:build unix

package claude

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// soon runs f and fails the test when it has not returned in five seconds.
func soon(t *testing.T, what string, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { f(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatalf("%s waited on a pipe", what)
	}
}

// A .claude.json or a settings.json that is a pipe is refused
// at once as unread, never waited on, and never read as no file.
//
// What it costs when this fails: a pipe planted in a Claude home stops every
// start and the plan, which read its trust and its settings, for good.
func TestAClaudeFileThatIsAPipeIsUnreadAndNeverWaitedOn(t *testing.T) {
	t.Parallel()
	h, path := homeWith(t, "")
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	soon(t, "Trusted", func() {
		if got, err := Trusted(h, "/w/acme"); got != spec.Unread || err == nil {
			t.Errorf("a pipe for .claude.json: %v, %v", got, err)
		}
	})
	soon(t, "Login", func() {
		if a := Login(h); a.Got != spec.Unread {
			t.Errorf("a pipe for .claude.json reads as %v (%s)", a.Got, a.Detail)
		}
	})
	if err := syscall.Mkfifo(filepath.Join(h.Dir, "settings.json"), 0o600); err != nil {
		t.Fatal(err)
	}
	soon(t, "ReadSettings", func() {
		if _, err := ReadSettings(h.Dir); err == nil || errors.Is(err, ErrNoSettings) {
			t.Errorf("a pipe for settings.json: %v", err)
		}
	})
}

// A .claude.json past the cap is refused whole, by the same
// words as before the read moved to go-files.
func TestAClaudeFilePastTheCapIsRefusedByName(t *testing.T) {
	t.Parallel()
	h, path := homeWith(t, "")
	if err := os.WriteFile(path, make([]byte, MaxGlobal+1), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := Trusted(h, "/w/acme"); got != spec.Unread || err == nil || !strings.Contains(err.Error(), "more than the") {
		t.Errorf("an oversized .claude.json: %v, %v", got, err)
	}
}
