package machine

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The kernel's version line says WSL: WSL2's fixture and WSL1's line are
// WSL, a plain Linux kernel is not, a machine with no Linux kernel is not,
// and a line that can't be read is unread with why, never "not WSL" (R5).
// The lines are fixtures; nothing here reads the machine's own.
//
// What it costs when this fails: doctor tells a WSL machine its /mnt files
// behave as Linux's, tells a plain Linux machine it is WSL, or says a
// machine whose kernel it could not read is not WSL.
func TestWSL(t *testing.T) {
	t.Parallel()
	fixture := func(name string) func() ([]byte, bool, error) {
		return func() ([]byte, bool, error) {
			b, err := os.ReadFile(filepath.Join("testdata", name))
			if err != nil {
				t.Fatal(err)
			}
			return b, false, nil
		}
	}
	line := func(s string) func() ([]byte, bool, error) {
		return func() ([]byte, bool, error) { return []byte(s), false, nil }
	}
	cases := []struct {
		name string
		read func() ([]byte, bool, error)
		want spec.Tri
		why  string
	}{
		{"WSL2", fixture("proc_version_wsl2"), spec.Yes, ""},
		{"WSL1", line("Linux version 4.4.0-19041-Microsoft (builder@example.com) (gcc version 5.4.0 (GCC) ) #1237-Microsoft Sat Sep 11 14:32:00 PST 2021"), spec.Yes, ""},
		{"plain Linux", fixture("proc_version_linux"), spec.No, ""},
		{"no Linux kernel", func() ([]byte, bool, error) { return nil, true, nil }, spec.No, ""},
		{"unreadable", func() ([]byte, bool, error) { return nil, false, errors.New("permission denied") }, spec.Unread, "WSL: permission denied"},
	}
	for _, c := range cases {
		if got, why := wslFrom(c.read); got != c.want || why != c.why {
			t.Errorf("%s: %v %q, want %v %q", c.name, got, why, c.want, c.why)
		}
	}
}
