package outchain

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/app/rostertree"
	domainroster "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// kept is a ledger that keeps each line appended, by project.
type kept struct{ lines []spec.LedgerEntry }

func (k *kept) AppendLedger(_ context.Context, project string, e spec.LedgerEntry) error {
	if project != "acme" {
		return fmt.Errorf("a line of %q, not acme's", project)
	}
	k.lines = append(k.lines, e)
	return nil
}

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

func load(t *testing.T) *domainroster.Formation {
	t.Helper()
	p := filepath.Join(t.TempDir(), "skein.toml")
	if err := os.WriteFile(p, []byte(roster), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := rostertree.ParseRoster(p, []byte(roster))
	if err != nil {
		t.Fatal(err)
	}
	return f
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
		f, l := load(t), &kept{}
		var w string
		Fleet{Roster: f, Ledger: l, Warn: func(format string, a ...any) { w = fmt.Sprintf(format, a...) }}.Note(t.Context(), c.from, c.to, false)
		if (w != "") != c.warn || len(l.lines) != map[bool]int{true: 1}[c.warn] {
			t.Errorf("%s to %s: warning %q, %d ledger lines, want warned %v", c.from, c.to, w, len(l.lines), c.warn)
		}
		if c.warn && (l.lines[0].Action != spec.LedgerOutOfChain || l.lines[0].Agent != c.to || l.lines[0].By != c.from) {
			t.Errorf("%s to %s: the count is %+v, want out-of-chain, to %s by %s", c.from, c.to, l.lines[0], c.to, c.from)
		}
		if c.warn && !strings.Contains(w, "lead is other-lead") {
			t.Errorf("%s to %s: the warning does not name the lead: %q", c.from, c.to, w)
		}
	}
	f, l := load(t), &kept{}
	var w string
	Fleet{Roster: f, Ledger: l, Warn: func(format string, a ...any) { w = fmt.Sprintf(format, a...) }}.Note(t.Context(), "builder-2", "reviewer", true)
	if w == "" {
		t.Error("a dry run did not warn")
	}
	if len(l.lines) != 0 {
		t.Errorf("a dry run wrote %d lines", len(l.lines))
	}
}

// A posted note's line names its sender, its length and its ticket, never
// its text, and a note outside the chain and the lanes is counted after it.
//
// What it costs when this fails: a watch never wakes for a note, or the
// note's text lands in the ledger, out of the inbox.
func TestAPostedNoteIsOneLineAndItsCount(t *testing.T) {
	t.Parallel()
	f, l := load(t), &kept{}
	n := spec.InboxNote{ID: "n1", From: "builder-2", Text: "a secret plan", Ticket: "me/acme#12"}
	Fleet{Roster: f, Ledger: l, Warn: func(string, ...any) {}}.Posted(t.Context(), "reviewer", n)
	if len(l.lines) != 2 {
		t.Fatalf("the ledger holds %+v, want the sent line and its count", l.lines)
	}
	sent := l.lines[0]
	if sent.Action != spec.LedgerSent || sent.Agent != "reviewer" || sent.By != "builder-2" || sent.Ticket != "me/acme#12" ||
		sent.Reason != "a note from builder-2, 13 characters" {
		t.Errorf("the sent line is %+v, want reviewer's, by builder-2, of 13 characters, about me/acme#12", sent)
	}
	if l.lines[1].Action != spec.LedgerOutOfChain {
		t.Errorf("the second line is %+v, want the out-of-chain count", l.lines[1])
	}
}

// Posted counts on the ledger the build wired under the state folder, and
// says the note went uncounted where none is wired.
//
// What it costs when this fails: a build that wires no ledger loses every
// note's line without a word, so no watch round wakes for it.
func TestPostedUsesTheWiredLedger(t *testing.T) { //nolint:paralleltest // serial: the wired ledger is the build's one
	f, l := load(t), &kept{}
	n := spec.InboxNote{ID: "n1", From: "hub", Text: "look"}
	var w string
	warn := func(format string, a ...any) { w = fmt.Sprintf(format, a...) }
	t.Cleanup(spec.RegisterLedger(nil))
	Posted(t.Context(), "/var/lib/skein", f, "builder-2", n, warn)
	if !strings.Contains(w, "not counted") {
		t.Errorf("with no ledger wired the warning is %q, want that the note went uncounted", w)
	}
	var at string
	spec.RegisterLedger(func(state string) spec.LedgerAppender { at = state; return l })
	Posted(t.Context(), "/var/lib/skein", f, "builder-2", n, warn)
	if at != "/var/lib/skein" || len(l.lines) != 1 || l.lines[0].Action != spec.LedgerSent {
		t.Errorf("the wired ledger under %q holds %+v, want the sent line under /var/lib/skein", at, l.lines)
	}
}
