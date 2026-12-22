package cmd

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// When machine.toml fails to load, doctor's warning about the roster's
// homes names machine.toml and says what check says, and no line blames
// skein.toml, which is fine. The control, a broken skein.toml with a good
// machine.toml, still names skein.toml.
//
// What it costs when this fails: a reader opens the roster that is fine, and
// the stale key in machine.toml stays.
func TestDoctorNamesTheFileThatDoesNotLoad(t *testing.T) {
	p := newProject(t, `project = "acme"
skein = "0.1"
launcher = "tmux"
cap = 2

[agents]
hub = { kind = "lead", repo = "me/acme" }
`)
	dir := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "skein")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	machineFile := filepath.Join(dir, "machine.toml")
	if err := os.WriteFile(machineFile, []byte("[guards]\naccount_threshold = 70\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	warned := func() string {
		return strings.Join(ReadDoctor(context.Background(), time.Now, p.file).Warnings, "\n")
	}
	w := warned()
	if !strings.Contains(w, "the roster's homes: "+machineFile+" does not load: ") || !strings.Contains(w, "guards.account_threshold was removed in v0.1.3; use account_reserve") {
		t.Errorf("a stale machine.toml key:\n%s", w)
	}
	if strings.Contains(w, p.file) {
		t.Errorf("a line blames skein.toml, which is fine:\n%s", w)
	}

	if err := os.WriteFile(machineFile, []byte("cap = 4\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p.file, []byte("project = \"acme\"\nthis is not toml\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if w = warned(); !strings.Contains(w, "the roster's homes: "+p.file+" does not load: ") || strings.Contains(w, machineFile) {
		t.Errorf("a broken skein.toml:\n%s", w)
	}
}
