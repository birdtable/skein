package repo

import (
	"bytes"
	"sort"
	"strings"
	"testing"
)

// #3450, fix 3b: every script under scripts/ that starts with a #! line can be run, since the
// hooks and the Makefile run it by its path. The mode is read from the checkout, which git writes
// from the committed mode. A file with no #! line (gates-width.mjs, which node runs) is left alone.
//
// What it costs when this fails: scripts/check-drain went in as 100644, and every drain push
// stopped at exit 126, "permission denied", before it checked anything.
func TestEveryScriptWithAShebangIsExecutable(t *testing.T) {
	t.Parallel()
	var bad []string
	for name, f := range repoTree(t) {
		if !strings.HasPrefix(name, "scripts/") || !bytes.HasPrefix(f.Data, []byte("#!")) {
			continue
		}
		if f.Mode&0o111 == 0 {
			bad = append(bad, name+" ("+f.Mode.String()+")")
		}
	}
	sort.Strings(bad)
	for _, b := range bad {
		t.Errorf("%s starts with #! and is not executable: git update-index --chmod=+x it", b)
	}
}
