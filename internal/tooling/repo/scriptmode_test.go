package repo

import (
	"bytes"
	"sort"
	"strings"
	"testing"
)

// Every script under scripts/ that starts with a #! line can be run, since the
// hooks and a person run it by its path. The mode is git's own, from its index, which every system
// reads alike: a checkout on Windows has no executable bit. A file with no #! line is left alone, and
// so is one git does not hold yet.
//
// What it costs when this fails: scripts/check-drain went in as 100644, and every drain push
// stopped at exit 126, "permission denied", before it checked anything.
func TestEveryScriptWithAShebangIsExecutable(t *testing.T) {
	t.Parallel()
	modes := indexModes(t, "scripts")
	var bad []string
	judged := 0
	for name, f := range repoTree(t) {
		if !strings.HasPrefix(name, "scripts/") || !bytes.HasPrefix(f.Data, []byte("#!")) {
			continue
		}
		mode, held := modes[name]
		if !held {
			continue
		}
		judged++
		if mode != "100755" {
			bad = append(bad, name+" ("+mode+")")
		}
	}
	if judged == 0 {
		t.Error("git's index holds no script with a #! line, so this checked nothing")
	}
	sort.Strings(bad)
	for _, b := range bad {
		t.Errorf("%s starts with #! and is not executable: git update-index --chmod=+x it", b)
	}
}
