package repo

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

const imagesDir = "../../../docs/images"

// smokePicture is a picture of the view's smoke set, as opposed to the README's others.
var smokePicture = regexp.MustCompile(`^view-(phone-)?(home|graph|agent|chat|replay|list)-(light|dark)\.png$`)

func fileHash(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// TestTheTwoPictureSetsMoveTogether holds the Mac's pictures, the design's truth, and
// Linux's, drawn by the other rasteriser, to one rule: neither changes without the other.
// linux/pairs.json names each Linux picture beside the hash of the Mac picture it was drawn
// against and its own, and lists the pictures Linux does not hold, with why. What it costs
// when this fails: a picture is redrawn on one machine, and the other's smoke run goes on
// holding the page to a picture that is no longer the design's.
func TestTheTwoPictureSetsMoveTogether(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(imagesDir, "linux", "pairs.json"))
	if err != nil {
		t.Fatalf("the Linux set has no manifest: draw it on Linux with make screens (%v)", err)
	}
	var m struct {
		Pictures map[string]struct{ Mac, Linux string }
		Skipped  map[string]string
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("docs/images/linux/pairs.json: %v", err)
	}
	ents, err := os.ReadDir(imagesDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		name := e.Name()
		if !smokePicture.MatchString(name) {
			continue
		}
		_, held := m.Pictures[name]
		_, skipped := m.Skipped[name]
		switch {
		case held && skipped:
			t.Errorf("%s is both held and skipped on Linux", name)
		case !held && !skipped:
			t.Errorf("%s is in neither of the Linux set's lists: draw it again on Linux with make screens", name)
		}
	}
	for name, p := range m.Pictures {
		if got := fileHash(t, filepath.Join(imagesDir, name)); got != p.Mac {
			t.Errorf("%s: the Mac's picture changed since Linux's was drawn: redraw the Linux set (make screens on Linux)", name)
		}
		if got := fileHash(t, filepath.Join(imagesDir, "linux", name)); got != p.Linux {
			t.Errorf("%s: Linux's picture changed without the Mac's: both sets are redrawn together", name)
		}
	}
	for name := range m.Skipped {
		if _, err := os.Stat(filepath.Join(imagesDir, name)); err != nil {
			t.Errorf("%s is skipped on Linux and is not a Mac picture: %v", name, err)
		}
	}
	linux, err := os.ReadDir(filepath.Join(imagesDir, "linux"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range linux {
		if e.Name() == "pairs.json" {
			continue
		}
		if _, ok := m.Pictures[e.Name()]; !ok {
			t.Errorf("docs/images/linux/%s is in no pair: it is stale, or the manifest is", e.Name())
		}
	}
}
