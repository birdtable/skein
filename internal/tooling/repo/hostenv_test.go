package repo

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/birdtable/go-testkit"
)

// hostFreeEnv is the environment a scratch run starts from: git's repository
// variables out (testkit.Clean), and the switches of the run that holds this
// test out too: a verify run's SKEIN_VERIFY changed what a scratch selector
// chose (#214). Nor is this test binary the skein on its PATH (B-672):
// TestMain puts it there as the installed skein, and a go-task run asks a
// skein on PATH for the machine's jobs, so a run it started ran this
// package's tests again, as `skein job --json`.
func hostFreeEnv() []string {
	var out []string
	for _, kv := range testkit.Clean(os.Environ()) {
		switch k, v, _ := strings.Cut(kv, "="); k {
		case "SKEIN_VERIFY", "SKEIN_TEST", "SKEIN_GATES", "SKEIN_GATE_SET", "SKEIN_TESTSEL":
			continue
		case "PATH":
			kv = "PATH=" + withoutThisBinary(v)
		}
		out = append(out, kv)
	}
	return out
}

// withoutThisBinary is path without the folders whose skein is this test
// binary, by its real path.
func withoutThisBinary(path string) string {
	self, err := os.Executable()
	if err == nil {
		self, err = filepath.EvalSymlinks(self)
	}
	if err != nil {
		return path
	}
	var keep []string
	for _, dir := range filepath.SplitList(path) {
		if r, err := filepath.EvalSymlinks(filepath.Join(dir, "skein")); err == nil && r == self {
			continue
		}
		keep = append(keep, dir)
	}
	return strings.Join(keep, string(os.PathListSeparator))
}
