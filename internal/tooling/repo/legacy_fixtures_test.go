package repo

import (
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"slices"
	"strings"
	"testing"
)

// legacyDir holds the state folders old releases wrote, one per tag, each made by
// scripts/legacy-fixture (#2795), as a path of the repository's tree.
const legacyDir = "internal/tooling/acceptance/testdata/legacy/"

// #2796: each legacy fixture is its MANIFEST exactly: every line a sha256 and a path in path
// order, each file there with that sha256, and no file the MANIFEST leaves out. A fixture is data
// from a real old binary, so a byte changed by hand, a file added or one lost is caught here, and
// the fix is scripts/legacy-fixture <tag>, never an edit. v0.2.1, the first v0.2 release, is the
// oldest held. The folders are read from the package's one read of the tree (repoTree).
//
// What it costs when this fails: a test of reading old state reads what someone thinks an old
// release wrote, not what it wrote, and a test that a v0.2 state folder opens with no loss
// holds against a folder no release made.
func TestLegacyFixturesMatchManifest(t *testing.T) {
	t.Parallel()
	byTag := map[string]map[string][]byte{}
	for rel, f := range repoTree(t) {
		tag, in, ok := strings.Cut(strings.TrimPrefix(rel, legacyDir), "/")
		if !strings.HasPrefix(rel, legacyDir) || !ok {
			continue
		}
		if byTag[tag] == nil {
			byTag[tag] = map[string][]byte{}
		}
		byTag[tag][in] = f.Data
	}
	for _, tag := range slices.Sorted(maps.Keys(byTag)) {
		checkManifest(t, legacyDir+tag, byTag[tag])
	}
	if byTag["v0.2.1"] == nil {
		t.Errorf("no v0.2 state folder under %s: %v", legacyDir, slices.Sorted(maps.Keys(byTag)))
	}
}

// checkManifest holds the fixture in dir, its files by their paths from dir, to its MANIFEST.
func checkManifest(t *testing.T, dir string, files map[string][]byte) {
	t.Helper()
	manifest, ok := files["MANIFEST"]
	if !ok {
		t.Errorf("%s has no MANIFEST", dir)
		return
	}
	var listed []string
	for line := range strings.Lines(string(manifest)) {
		sum, rel, ok := strings.Cut(strings.TrimSuffix(line, "\n"), "  ")
		if !ok || len(sum) != sha256.Size*2 || rel == "" {
			t.Errorf("%s: a MANIFEST line is not <sha256>  <path>: %q", dir, line)
			continue
		}
		listed = append(listed, rel)
		b, ok := files[rel]
		if !ok {
			t.Errorf("%s: the MANIFEST names %s, which is not there", dir, rel)
			continue
		}
		if got := sha256.Sum256(b); hex.EncodeToString(got[:]) != sum {
			t.Errorf("%s: %s is not the file the MANIFEST holds: sha256 %x, MANIFEST %s; make it again with scripts/legacy-fixture, never by hand",
				dir, rel, got, sum)
		}
	}
	if !slices.IsSorted(listed) {
		t.Errorf("%s: the MANIFEST is not in path order: %v", dir, listed)
	}
	for _, rel := range slices.Sorted(maps.Keys(files)) {
		if rel != "MANIFEST" && !slices.Contains(listed, rel) {
			t.Errorf("%s: %s is in the folder and not in its MANIFEST", dir, rel)
		}
	}
}
