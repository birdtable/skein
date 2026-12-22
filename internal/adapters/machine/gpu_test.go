package machine

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/birdtable/go-testkit/fake"
)

// fakeSMI points SKEIN_NVIDIA_SMI at a stand-in that prints out, or for a
// code that is not 0 says the driver's failure on stderr and exits code, as
// nvidia-smi would.
func fakeSMI(t *testing.T, out string, code int) {
	t.Helper()
	steps := []fake.Step{fake.Out(out)}
	if code != 0 {
		steps = []fake.Step{fake.Err("NVIDIA-SMI has failed because it could not communicate with the NVIDIA driver.\n"), fake.Exit(code)}
	}
	t.Setenv("SKEIN_NVIDIA_SMI", fake.Program(t, t.TempDir(), "nvidia-smi", steps...))
}

// The fixture of nvidia-smi's output reads total and free GPU
// memory, summed over its GPUs. An output that does not read, a tool that
// fails, a tool that lists no GPU and a missing tool are unread, with why:
// never 0 (R5).
//
// What it costs when this fails: a machine with no GPU reads as one with a
// GPU and no memory free, and a local model is never placed, or is placed
// on memory nobody read.
func TestGPU(t *testing.T) {
	ctx := context.Background()
	fixture, err := os.ReadFile(filepath.Join("testdata", "gpu_smi.txt"))
	if err != nil {
		t.Fatal(err)
	}
	fakeSMI(t, string(fixture), 0)
	g := GPU(ctx)
	if g.Unread != "" || g.Devices != 2 || g.Total == nil || *g.Total != (24576+24576)<<20 || g.Free == nil || *g.Free != (23012+1024)<<20 {
		t.Fatalf("the fixture: %+v", g)
	}

	for name, c := range map[string]struct {
		out  string
		code int
		why  string
	}{
		"unparseable":    {"[N/A], [N/A]\n", 0, "not a GPU's total and free memory"},
		"one field":      {"24576\n", 0, "not a GPU's total and free memory"},
		"no GPU listed":  {"\n", 0, "listed no GPU"},
		"the tool fails": {"", 9, "could not communicate with the NVIDIA driver"},
	} {
		fakeSMI(t, c.out, c.code)
		if g := GPU(ctx); g.Total != nil || g.Free != nil || g.Devices != 0 || !strings.Contains(g.Unread, c.why) {
			t.Errorf("%s: total %s, free %s, unread %q", name, mib(g.Total), mib(g.Free), g.Unread)
		}
	}

	t.Setenv("SKEIN_NVIDIA_SMI", filepath.Join(t.TempDir(), "nvidia-smi"))
	if g := GPU(ctx); g.Total != nil || g.Free != nil || g.Unread == "" {
		t.Errorf("a missing tool: total %s, free %s, unread %q", mib(g.Total), mib(g.Free), g.Unread)
	}
	t.Setenv("SKEIN_NVIDIA_SMI", "")
	if g := GPU(ctx); g.Total != nil || !strings.Contains(g.Unread, "SKEIN_NVIDIA_SMI") {
		t.Errorf("under go test with no SKEIN_NVIDIA_SMI: total %s, free %s, unread %q", mib(g.Total), mib(g.Free), g.Unread)
	}
}

// mib is a GPU figure as a person reads it: unread for nil.
func mib(n *int64) string {
	if n == nil {
		return "unread"
	}
	return strconv.FormatInt(*n>>20, 10) + " MiB"
}
