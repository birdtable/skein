package repo

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// referenceFix is a fix line in site/frozen.txt: a reference file, the
// sha256 it has after the fix, the issue and the reason.
var referenceFix = regexp.MustCompile(`^(site/test/reference/\S+\.html) ([0-9a-f]{64}) #[0-9]+ \S.*$`)

// Ruling 82, the parity rule: the page is held to site/test/reference, so
// the reference is never changed to make a fix pass. Each reference file is
// as it was frozen, or as a fix line in site/frozen.txt says it is after
// that fix: its path, its new sha256, the issue and the reason.
//
// What it costs when this fails: parity passes against a reference moved
// to match the page, and the page drifts from the design with every gate
// green.
func TestTheReferenceIsOnlyChangedByAFix(t *testing.T) {
	t.Parallel()
	// The sha256 of each reference file as ruling 82 froze it (#2170), its
	// line ends taken as "\n". Parity holds the page to these files, so they
	// move only for a fix that site/frozen.txt names.
	referenceFrozen := map[string]string{
		"site/test/reference/view.html":    "c17e33cda227d0675d5871ecddaca25cf565fddcc914777cad970f2f4abd37e5",
		"site/test/reference/harness.html": "1a3c5c5aecc8c4838907d6f6ce81a2acbcc038e92286504dc6b13c59cda7f3e8",
	}
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "site", "frozen.txt"))
	if err != nil {
		t.Fatal(err)
	}
	fixed := map[string]map[string]bool{}
	for line := range strings.SplitSeq(string(b), "\n") {
		if m := referenceFix.FindStringSubmatch(line); m != nil {
			if referenceFrozen[m[1]] == "" {
				t.Errorf("site/frozen.txt names a fix to %s, which is not a frozen reference file", m[1])
			}
			if fixed[m[1]] == nil {
				fixed[m[1]] = map[string]bool{}
			}
			fixed[m[1]][m[2]] = true
		}
	}
	for path, frozen := range referenceFrozen {
		got, err := os.ReadFile(filepath.Join("..", "..", "..", filepath.FromSlash(path)))
		if err != nil {
			t.Errorf("%s: %v", path, err)
			continue
		}
		sum := sha256.Sum256(bytes.ReplaceAll(got, []byte("\r\n"), []byte("\n")))
		digest := hex.EncodeToString(sum[:])
		if digest != frozen && !fixed[path][digest] {
			t.Errorf("%s changed (sha256 %s) and no fix in site/frozen.txt names it: add `%s %s #<issue> <the fix>`, and run make parity for a fresh stamp", path, digest, path, digest)
		}
	}
}
