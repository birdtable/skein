package rostertree

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// machine.toml read once is handed back while it and its folder stand; an
// edit is read, a folder every account can write is refused again, and a
// file written a moment ago is read every time, whatever its time says.
//
// What it costs when this fails: the Engine's worker reads and checks
// machine.toml again for every command it serves; or, kept too long, a
// raised cap or a folder made unsafe goes unread until the worker restarts.
func TestMachineTomlIsKeptWhileItAndItsFolderStand(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(isolate.TempDir(t), "skein")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "machine.toml")
	put := func(body string, age time.Duration) {
		t.Helper()
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		then := time.Now().Add(-age)
		if err := os.Chtimes(p, then, then); err != nil {
			t.Fatal(err)
		}
	}
	capOf := func(what string) int {
		t.Helper()
		c, err := ReadMachine(p)
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		if c.Cap == nil {
			t.Fatalf("%s: no cap read", what)
		}
		return *c.Cap
	}

	put("cap = 3\n", time.Hour)
	if capOf("the first read") != 3 || capOf("the second read") != 3 {
		t.Fatal("the cap read is not 3")
	}
	put("cap = 4\n", time.Hour-time.Minute)
	if got := capOf("after the edit"); got != 4 {
		t.Fatalf("after the edit the cap reads %d, want 4", got)
	}

	if testkit.KeepsModes(t) {
		if err := os.Chmod(dir, 0o707); err != nil {
			t.Fatal(err)
		}
		_, err := ReadMachine(p)
		if u := (*machine.Untrusted)(nil); !errors.As(err, &u) {
			t.Errorf("with its folder writable by every account, machine.toml read %v, want it refused", err)
		}
		if err := os.Chmod(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	} else {
		t.Log("not measured: this system keeps no mode bits, so no chmod opens the folder to every account; the edit and the same-time write are measured")
	}

	// two writes of one size at one time: only a read of each tells them apart
	put("cap = 5\n", 0)
	st, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if got := capOf("a moment after a write"); got != 5 {
		t.Fatalf("a moment after a write the cap reads %d, want 5", got)
	}
	if err := os.WriteFile(p, []byte("cap = 6\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(p, st.ModTime(), st.ModTime()); err != nil {
		t.Fatal(err)
	}
	if got := capOf("a second write at the same time"); got != 6 {
		t.Errorf("a file written a moment ago was kept: the cap reads %d, want 6", got)
	}
}
