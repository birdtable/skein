package rostertree

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

func TestMachineTomlIsReadAndATypoRefused(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	path := filepath.Join(dir, "machine.toml")
	if _, err := ReadMachine(path); !errors.Is(err, spec.ErrNoMachineFile) {
		t.Errorf("no file: %v", err)
	}
	_ = os.WriteFile(path, []byte("cap = 12\n\n[profiles.mini]\nram = \"64G\"\ncores = 10\nreserve = \"12G\"\nheadroom = 0.15\nswap = \"none\"\n"), 0o600)
	c, err := ReadMachine(path)
	if err != nil || *c.Cap != 12 || c.Profiles["mini"].RAM != "64G" || *c.Profiles["mini"].Cores != 10 {
		t.Errorf("%+v %v", c, err)
	}
	_ = os.WriteFile(path, []byte("cpa = 12\n"), 0o600)
	if c, err := ReadMachine(path); err != nil || len(c.Unknown) != 1 || !strings.Contains(c.Unknown[0].Msg, "cpa is not a key") {
		t.Errorf("a typo, warned: %+v %v", c.Unknown, err)
	}
	_ = os.WriteFile(path, []byte("lockd = [\"cap\"]\n"), 0o600)
	if _, err := ReadMachine(path); err == nil || !strings.Contains(err.Error(), "lockd is not a key skein knows") {
		t.Errorf("a typo in the security class: %v", err)
	}
	_ = os.WriteFile(path, []byte("cap = \n"), 0o600)
	if _, err := ReadMachine(path); err == nil {
		t.Error("a broken file read")
	}
}
