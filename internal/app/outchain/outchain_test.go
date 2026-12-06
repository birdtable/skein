package outchain

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
)

const roster = `project = "acme"
skein = "0.1"
launcher = "tmux"
cap = 4

[agents]
hub = { kind = "builder", repo = "me/acme" }
builder-2 = { kind = "builder", repo = "me/acme", reports_to = "hub" }
other-lead = { kind = "builder", repo = "me/acme" }
reviewer = { kind = "builder", repo = "me/acme", reports_to = "other-lead" }
checker = { kind = "builder", repo = "me/acme", reports_to = "other-lead" }

[lanes]
review = ["builder-2", "checker"]
`

func load(t *testing.T, src string) (*formation.Formation, paths.Dirs) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "skein.toml")
	if err := os.WriteFile(p, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := formation.Parse(p, []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	return f, paths.Dirs{State: t.TempDir()}
}

// A note outside the chain and the lanes earns a warning and one count; one
// inside either earns neither; a dry run warns and counts nothing.
func TestANoteOutsideTheChainAndTheLanesIsWarnedAndCounted(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		from, to string
		warn     bool
	}{
		{"builder-2", "reviewer", true},
		{"builder-2", "hub", false},
		{"hub", "builder-2", false},
		{"hub", "reviewer", true},
		{"builder-2", "checker", false},
		{"operator", "reviewer", false},
		{"reviewer", "checker", false},
		{"stranger", "reviewer", true},
	} {
		f, d := load(t, roster)
		var w string
		Note(d, f, c.from, c.to, false, func(format string, a ...any) { w = fmt.Sprintf(format, a...) })
		lines, _, _ := ledger.Read(d, "acme")
		if (w != "") != c.warn || len(lines) != map[bool]int{true: 1}[c.warn] {
			t.Errorf("%s to %s: warning %q, %d ledger lines, want warned %v", c.from, c.to, w, len(lines), c.warn)
		}
		if c.warn && !strings.Contains(w, "lead is other-lead") {
			t.Errorf("%s to %s: the warning does not name the lead: %q", c.from, c.to, w)
		}
	}
	f, d := load(t, roster)
	var w string
	Note(d, f, "builder-2", "reviewer", true, func(format string, a ...any) { w = fmt.Sprintf(format, a...) })
	if w == "" {
		t.Error("a dry run did not warn")
	}
	if lines, _, _ := ledger.Read(d, "acme"); len(lines) != 0 {
		t.Errorf("a dry run wrote %d lines", len(lines))
	}
}
