package machine

import (
	"errors"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// go-proc's kernel.WSL says WSL, skein's reading keeps its three answers: a
// WSL kernel is WSL, any other is not, and a kernel that can't be read is
// unread with why, never "not WSL" (R5). Which kernels are WSL's is go-proc's
// to hold, in its own tests; nothing here reads the machine's own.
//
// What it costs when this fails: doctor tells a WSL machine its /mnt files
// behave as Linux's, tells a plain Linux machine it is WSL, or says a
// machine whose kernel it could not read is not WSL.
func TestWSL(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		read func() (bool, error)
		want spec.Tri
		why  string
	}{
		{"a WSL kernel", func() (bool, error) { return true, nil }, spec.Yes, ""},
		{"not WSL", func() (bool, error) { return false, nil }, spec.No, ""},
		{"unreadable", func() (bool, error) { return false, errors.New("permission denied") }, spec.Unread, "WSL: permission denied"},
	}
	for _, c := range cases {
		if got, why := wslFrom(c.read); got != c.want || why != c.why {
			t.Errorf("%s: %v %q, want %v %q", c.name, got, why, c.want, c.why)
		}
	}
}
