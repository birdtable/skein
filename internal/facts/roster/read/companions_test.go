package read

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path"
	"path/filepath"
	"slices"
	"testing"

	"github.com/birdtable/go-files/trust/trusttest"
)

// What it costs when this fails: a brief carries an instruction file whose
// digest does not move with its contents, so a start records the same hash
// for different instructions, or an unreadable file is briefed as empty.
func TestCompanions(t *testing.T) {
	t.Parallel()
	dir := copyProject(t)
	f, _, err := ProjectFiles(Paths{Roster: filepath.Join(dir, "skein.toml")})
	if err != nil {
		t.Fatal(err)
	}
	got := Companions(f)
	var shown []string
	for _, c := range got {
		shown = append(shown, c.Level+":"+c.Path)
		b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(c.Path)))
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(b)
		if want := hex.EncodeToString(sum[:]); c.Digest != want || c.Bytes != len(b) || c.Unread {
			t.Errorf("%s: digest %s, %d bytes, unread %v: want %s, %d bytes", c.Path, c.Digest, c.Bytes, c.Unread, want, len(b))
		}
	}
	want := []string{"project:skein.md", "kind:kinds/builder.md", "kind:kinds/lead.md", "kind:kinds/orchestrator.md", "agent:agents/web-builder.md"}
	if !slices.Equal(shown, want) {
		t.Errorf("companions %v, want %v", shown, want)
	}

	locked := filepath.Join(dir, KindsDir, "lead.md")
	trusttest.Held(t)
	trusttest.Deny(t, locked)
	for _, c := range Companions(f) {
		if c.Path != path.Join("kinds", "lead.md") {
			continue
		}
		if !c.Unread || c.Digest != "" || c.Bytes != 0 {
			t.Errorf("a file this account cannot read: unread %v, digest %q, %d bytes: want unread, no digest, no size", c.Unread, c.Digest, c.Bytes)
		}
	}
}
