package repo

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// frozenDigest is the sha256 of site/frozen.txt's frozen list, its bare
// paths sorted, one per line. A path added to the list moves it, so a new
// file can only come in through an allowlist line with its reason.
const frozenDigest = "230a8f59fd1bfcb9a9c7ce096955c6bf4a528f47214e35738d56ce79ca83e957"

// frozenAllowed is an allowlist line: a path, the issue and the reason.
var frozenAllowed = regexp.MustCompile(`^(site/src/\S+) #[0-9]+ \S.*$`)

// Ruling 82: the Astro page gets no new screen, component or style. It is
// fixed only where it breaks the build or misleads. So every file under
// site/src is one site/frozen.txt names: in the frozen list, which its
// digest holds, or on an allowlist line that names the issue and the
// reason. It goes with the Astro tree.
//
// What it costs when this fails: work goes into a frozen page, and the redesign inherits screens nobody asked for.
func TestTheAstroTreeIsFrozen(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "site", "frozen.txt"))
	if err != nil {
		t.Fatal(err)
	}
	var frozen []string
	named := map[string]bool{}
	for n, line := range strings.Split(strings.TrimRight(string(b), "\n"), "\n") {
		switch m := frozenAllowed.FindStringSubmatch(line); {
		case line == "" || strings.HasPrefix(line, "#"), referenceFix.MatchString(line):
		case m != nil:
			named[m[1]] = true
		case strings.HasPrefix(line, "site/src/") && !strings.ContainsAny(line, " \t"):
			frozen = append(frozen, line)
			named[line] = true
		default:
			t.Errorf("site/frozen.txt:%d is neither a frozen path nor a path, an issue and a reason: %q", n+1, line)
		}
	}
	slices.Sort(frozen)
	sum := sha256.Sum256([]byte(strings.Join(frozen, "\n") + "\n"))
	if got := hex.EncodeToString(sum[:]); got != frozenDigest {
		t.Errorf("site/frozen.txt's frozen list moved (digest %s): a new file goes on a line of its own with its issue and reason", got)
	}
	if len(frozen) == 0 {
		t.Error("site/frozen.txt froze nothing")
	}
	for path := range repoTree(t) {
		if strings.HasPrefix(path, "site/src/") && !named[path] {
			t.Errorf("%s is new under site/src, which ruling 82 froze: add `%s #<issue> <reason>` to site/frozen.txt", path, path)
		}
	}
}
