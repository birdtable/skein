package hatch

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// #4694: a clone that pins hatch in tools/hatch.mod is armed and read by
// that hatch, through go tool in the clone, never the machine's; a clone
// that pins none keeps hatch on PATH.
//
// What it costs when this fails: a machine's older hatch reads a newer
// pin's install as unarmed, or arms the clone with the wrong pin, and every
// push reads red on armed.
func TestAClonesPinnedHatchArmsIt(t *testing.T) {
	t.Parallel()
	pinned, plain := isolate.TempDir(t), isolate.TempDir(t)
	if err := os.MkdirAll(filepath.Join(pinned, "tools"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pinned, "tools", "hatch.mod"), []byte("module tools\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if pre := Pinned(pinned); strings.Join(pre, " ") != "tool -modfile=tools/hatch.mod hatch" {
		t.Errorf("pinned: %q", pre)
	}
	if pre := Pinned(plain); pre != nil {
		t.Errorf("no pin: %q", pre)
	}
}
