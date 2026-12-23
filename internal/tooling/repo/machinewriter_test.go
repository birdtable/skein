package repo

// One writer per file: machine.toml is the person's file and nobody writes it. A scan of
// the Go that ships for a write call whose arguments name the machine file: the path reader
// (ConfigPath), the config's MachineFile, or the literal "machine.toml", directly or through a
// variable assigned from one of them in the same function (writescan_test.go).

import (
	"slices"
	"strings"
	"testing"
)

// machineScan finds a write of machine.toml, by the roster's own save too.
func machineScan() writeScan {
	return writeScan{
		names:   []string{"ConfigPath", "MachineFile"},
		literal: func(s string) bool { return strings.Contains(s, "machine.toml") },
		calls:   writeCalls(map[string][]string{"edit": {"Save", "Create"}}),
	}
}

// What it costs when this fails: skein rewrites the person's machine.toml, with a comment
// lost, a key reordered or a limit they set changed, and the one-writer rule is a
// sentence nothing holds.
func TestNothingWritesMachineToml(t *testing.T) {
	hits := machineScan().tree(t, "internal/tooling/")
	for _, h := range hits {
		t.Errorf("%s writes machine.toml, which is the person's file and nobody's to write", h)
	}
}

// The scan finds a write through the path reader, through a variable, and by the literal, and
// leaves a read and a write of another file alone.
func TestTheMachineScanFindsAWrite(t *testing.T) {
	src := []byte(`package x

import (
	"os"
	"github.com/birdtable/go-files/write"
)

func direct() { _ = write.File(machine.ConfigPath(), nil) }
func viaVar() {
	p, _ := machine.ConfigPath()
	q := p + ".bak"
	_ = os.Rename(p, q)
}
func literal() { _ = os.WriteFile(filepath.Join(dir, "machine.toml"), nil, 0o600) }
func field(c Config) { _, _ = os.Create(c.MachineFile) }
func saved() { _ = edit.Save(machine.ConfigPath(), nil) }
func reads() { _, _ = os.ReadFile(machine.ConfigPath()) }
func other() { _ = write.File(filepath.Join(dir, "skein.toml"), nil) }
`)
	got, err := machineScan().file("x.go", src)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"x.go:8: write.File", "x.go:12: os.Rename", "x.go:14: os.WriteFile", "x.go:15: os.Create", "x.go:16: edit.Save"}
	if !slices.Equal(got, want) {
		t.Errorf("found %q, want %q", got, want)
	}
}
