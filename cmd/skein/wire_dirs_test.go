package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/go-files/appdirs"

	"github.com/birdtable/skein/internal/cli/cmd"
)

// The entry reads skein's folders from the process it runs in, through
// dirs.ReadHere, and wires that read as cmd.ReadDirs, so the folders a
// command is handed are the ones it was run with (#3455). appdirs.Sources says which variable moves each folder on the
// system the test is built for, so the test names no system: the state
// folder's variable moves State, and a folder no variable moves sits under
// the home.
func TestTheEntryReadsTheFoldersFromItsProcess(t *testing.T) {
	src, err := appdirs.Sources(appdirs.XDG)
	if err != nil {
		t.Fatal(err)
	}
	home, state := t.TempDir(), t.TempDir()
	t.Setenv(appdirs.HomeVar, home)
	for _, v := range []string{src.Config, src.Cache, src.Run, src.Data} {
		if v != "" && v != src.State {
			t.Setenv(v, "")
		}
	}
	if src.State != "" {
		t.Setenv(src.State, state)
	}
	if cmd.ReadDirs == nil {
		t.Fatal("the binary wires no reader of skein's folders: every command refuses as unread")
	}
	d, err := cmd.ReadDirs()
	if err != nil {
		t.Fatal(err)
	}
	if d.Home != home {
		t.Errorf("the entry's home: %q, want %q", d.Home, home)
	}
	under := func(what, got, from string) {
		t.Helper()
		base := home
		if from != "" && from == src.State {
			base = state
		}
		if !strings.HasPrefix(got, base+string(filepath.Separator)) {
			t.Errorf("%s: %q is not under %q", what, got, base)
		}
	}
	under("state", d.State, src.State)
	under("data", d.Data, src.Data)
	under("config", d.Config, src.Config)
}
