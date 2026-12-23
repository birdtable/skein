package door

import (
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/go-socket/listen"
	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The socket a killed engine left is replaced by a door whose caller is
// Alone, and refused and left by one that is not. A live socket is refused
// either way, one made by a program that takes no lock file included, and
// still there after. Where the door is a pipe nothing is left to replace, and
// Alone opens as any door does, and is refused at a live one.
//
// What it costs when this fails: after a crash no engine starts until a
// person removes the socket, or a second engine takes a live one's.
func TestOnlyADoorAloneReplacesALeftSocket(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name       string
		live       bool
		opts       []Option
		opens      bool
		pipesOpens bool
	}{
		{"left, alone", false, []Option{Alone()}, true, true},
		{"left, not alone", false, nil, false, true},
		{"live, alone", true, []Option{Alone()}, false, false},
		{"live, not alone", true, nil, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			folder := filepath.Join(testkit.ShortDir(t), Folder)
			if err := os.Mkdir(folder, FolderMode); err != nil {
				t.Fatal(err)
			}
			addr, err := listen.Local(folder, Name)
			if err != nil {
				t.Fatal(err)
			}
			want := tc.opens
			var before os.FileInfo
			if spec.IsPipe(addr) {
				want = tc.pipesOpens
				if tc.live {
					first, err := Open(t.Context(), folder, &keeper{})
					if err != nil {
						t.Fatal(err)
					}
					t.Cleanup(func() { _ = first.Close() })
				}
			} else {
				l, err := (&net.ListenConfig{}).Listen(t.Context(), "unix", addr)
				if err != nil {
					t.Fatal(err)
				}
				l.(*net.UnixListener).SetUnlinkOnClose(false) //nolint:forcetypeassert // a unix listener is one
				if tc.live {
					t.Cleanup(func() { _ = l.Close() })
				} else if err := l.Close(); err != nil {
					t.Fatal(err)
				}
				if before, err = os.Lstat(addr); err != nil {
					t.Fatalf("no socket was left to test with: %v", err)
				}
			}
			d, err := Open(t.Context(), folder, &keeper{}, tc.opts...)
			if err == nil {
				t.Cleanup(func() { _ = d.Close() })
			}
			if (err == nil) != want {
				t.Fatalf("the door opened: %v (%v), want %v", err == nil, err, want)
			}
			if before == nil || want {
				return
			}
			if after, err := os.Lstat(addr); err != nil || !os.SameFile(before, after) {
				t.Errorf("the refused socket was not left as it was: %v", err)
			}
		})
	}
}
