package hatch

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// #4694: a clone that pins hatch in tools/hatch.mod is armed and read by
// that hatch, through go tool in the clone, never the machine's; a clone
// that pins none keeps hatch on PATH; a missing program is ErrNoArmer.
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
	var asked []string
	look := func(name string) (string, error) {
		asked = append(asked, name)
		return "/bin/" + name, nil
	}
	if p, pre, err := choose(pinned, look); err != nil || p != "/bin/go" || strings.Join(pre, " ") != "tool -modfile=tools/hatch.mod hatch" {
		t.Errorf("pinned: %s %q %v", p, pre, err)
	}
	if p, pre, err := choose(plain, look); err != nil || p != "/bin/hatch" || len(pre) != 0 {
		t.Errorf("no pin: %s %q %v", p, pre, err)
	}
	if strings.Join(asked, " ") != "go hatch" {
		t.Errorf("looked for %q", asked)
	}
	none := func(string) (string, error) { return "", errors.New("not found") }
	for _, dir := range []string{pinned, plain} {
		if _, _, err := choose(dir, none); !errors.Is(err, spec.ErrNoArmer) {
			t.Errorf("%s with no program: %v", dir, err)
		}
	}
}
