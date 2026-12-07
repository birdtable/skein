package dirs

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/go-files/appdirs"

	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// skein's sockets go in the run folder where the system gives one, and
// otherwise in this account's own temp folder for skein, which go-files'
// appdirs makes private; never under the state folder.
//
// What it costs when this fails: on a Mac with a deep state folder the
// Engine's socket path passes 104 bytes and the Engine never listens, or the
// socket sits in a folder another account may enter.
func TestSocketsGoInTheRunFolderElseThisAccountsTempFolder(t *testing.T) {
	t.Parallel()
	state := filepath.Join(string(filepath.Separator), "s", "skein")
	if got, err := Sockets(paths.Dirs{State: state, Run: "/run/user/1000/skein"}); err != nil || got != "/run/user/1000/skein" {
		t.Errorf("with a run folder: %q, %v", got, err)
	}
	got, err := Sockets(paths.Dirs{State: state})
	if err != nil {
		t.Fatal(err)
	}
	temp, err := appdirs.Temp(names.Tool)
	if err != nil {
		t.Fatal(err)
	}
	if got != temp || !strings.HasPrefix(filepath.Base(got), names.Tool) || strings.HasPrefix(got, state) {
		t.Errorf("with no run folder: %q, want this account's temp folder for skein, %q", got, temp)
	}
}
