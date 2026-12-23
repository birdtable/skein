package read

import (
	"os"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// Whatever machine.toml holds, Machine returns its Doc or an error that names
// the file, and never panics; a file it read is never said to be missing, and
// its [guards] read too, each finding on a line of the file.
//
// What it costs when this fails: every command panics on a typo in
// machine.toml, or a machine's limits are read as none with no word.
func FuzzReadMachine(f *testing.F) {
	f.Add(seed(f, "../../../tooling/fixtures/acme/xdg/skein/machine.toml"))
	f.Add(seed(f, "testdata/machine_guards.toml"))
	f.Add([]byte(nil))
	f.Add([]byte("[memory]\nswap_used = \"lots\"\n[jobs.x]\nslots = -1\n"))
	f.Add([]byte("[[accounts.homes]]\nlabel = \"work\"\n[guards]\ngui = { mode = 1 }\n"))
	f.Add([]byte("guards = 3\n[guards.gui]\n"))
	f.Fuzz(func(t *testing.T, src []byte) {
		home := isolate.TempDir(t)
		system, path := machineIn(t, home)
		if err := os.WriteFile(path, src, 0o600); err != nil {
			t.Fatal(err)
		}
		doc, err := Machine(system, home, func(string) string { return "" })
		if err != nil {
			if !strings.HasPrefix(err.Error(), path) {
				t.Fatalf("the error does not start with the file: %v", err)
			}
			return
		}
		if doc.Missing || doc.Path != path || doc.Level != MachineLevel {
			t.Fatalf("read %s as %+v", path, doc)
		}
		_, finds, err := MachineGuardsOf(path, src)
		if err != nil {
			t.Fatalf("its guards do not read, and it did: %v", err)
		}
		for _, x := range finds {
			if x.At.Line < 1 || x.At.Line > strings.Count(string(src), "\n")+1 {
				t.Fatalf("a finding at line %d of a file of %d: %s", x.At.Line, strings.Count(string(src), "\n")+1, x.Text)
			}
		}
	})
}
