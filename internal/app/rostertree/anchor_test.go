package rostertree

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	domainroster "github.com/birdtable/skein/internal/domain/roster"
)

// [record] anchor names a time stamp service or a folder, with how often;
// anything else is refused, and a roster without it anchors nowhere.
func TestRecordAnchor(t *testing.T) {
	t.Parallel()
	base := "fleet = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 2\n"
	// A full path as this system has it: on Windows it names a drive.
	folder, err := filepath.Abs("/srv/receipts")
	if err != nil {
		t.Fatal(err)
	}
	folder = filepath.ToSlash(folder)
	for line, want := range map[string]struct {
		kind  string
		every time.Duration
		bad   string
	}{
		"": {},
		`anchor = { to = "https://tsa.example.com/stamp" }`:   {kind: domainroster.AnchorService, every: time.Hour},
		`anchor = { to = "` + folder + `", every = "15m" }`:   {kind: domainroster.AnchorFolder, every: 15 * time.Minute},
		`anchor = { to = "receipts" }`:                        {bad: "[record] anchor to"},
		`anchor = { to = "https://u:p@tsa.example.com" }`:     {bad: "[record] anchor to"},
		`anchor = { to = "https://tsa.example.com?key=1" }`:   {bad: "[record] anchor to"},
		`anchor = { to = "` + folder + `", every = "never" }`: {bad: "anchor every"},
	} {
		src := base
		if line != "" {
			src += "[record]\n" + line + "\n"
		}
		f, err := ParseRoster("skein.toml", []byte(src))
		if want.bad != "" {
			if err == nil || !strings.Contains(err.Error(), want.bad) {
				t.Errorf("%s: %v, want %q", line, err, want.bad)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", line, err)
			continue
		}
		a := f.Anchoring()
		if (a == nil) != (want.kind == "") || a != nil && (a.Kind() != want.kind || a.Interval() != want.every) {
			t.Errorf("%s: read as %+v", line, a)
		}
	}
}
