package ledger

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// runbook is the page that says what a runs.jsonl can hold and what
// Verify says of it (#1468).
const runbook = "../../../docs/ledger-chain.md"

// statesDir holds one fixture per state the runbook names.
const statesDir = "testdata/states"

// stateRow is a row of the runbook's state table: | state | `fixture` | what Verify says |.
var stateRow = regexp.MustCompile("^\\| ([a-z][a-z-]*) \\| `([a-z-]+\\.jsonl)` \\| ([^|]+) \\|$")

// says is a Report as the runbook's table words it.
func says(r Report) string {
	s := fmt.Sprintf("%d lines, %d unchained, ", r.Lines, r.Unchained)
	if r.First == nil {
		return s + "holds"
	}
	return s + fmt.Sprintf("fails at line %d: %s", r.First.Line, r.First.Kind)
}

// Each state of runs.jsonl the runbook names is a fixture that Append
// wrote, and Verify says of it what the runbook says, word for word; no
// fixture is left without its row. SKEIN_GOLDEN=write writes the fixtures
// again, from Append.
//
// What it costs when this fails: the page an operator reads before
// touching the one store that cannot be rebuilt says something Verify
// does not.
func TestTheRunbookSaysWhatVerifySays(t *testing.T) {
	t.Parallel()
	if os.Getenv("SKEIN_GOLDEN") == "write" {
		writeStates(t)
	}
	page, err := os.ReadFile(runbook)
	if err != nil {
		t.Fatal(err)
	}
	var named []string
	for line := range strings.SplitSeq(string(page), "\n") {
		m := stateRow.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil {
			continue
		}
		named = append(named, m[2])
		b, err := os.ReadFile(filepath.Join(statesDir, m[2]))
		if err != nil {
			t.Errorf("the runbook's %s state has no fixture: %v", m[1], err)
			continue
		}
		rep, err := Verify(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		if got, want := says(rep), strings.TrimSpace(m[3]); got != want {
			t.Errorf("the runbook says %s is %q; Verify says %q", m[1], want, got)
		}
	}
	if len(named) < len(stateFixtures) {
		t.Errorf("the runbook's table names %d states, %v; there are %d", len(named), named, len(stateFixtures))
	}
	have, err := filepath.Glob(filepath.Join(statesDir, "*.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range have {
		if !slices.Contains(named, filepath.Base(p)) {
			t.Errorf("%s is the fixture of no state in the runbook", p)
		}
	}
}

// stateFixtures is how each state's fixture is made: what Append writes,
// and what a person, a crash or an older skein does to the file around it.
var stateFixtures = map[string]func(s *stateLog){ //nolint:gochecknoglobals // the fixtures' recipes, read by the test and its writer
	"unchained.jsonl": func(s *stateLog) { s.old(3) },
	"chained.jsonl":   func(s *stateLog) { s.append(3) },
	"upgraded.jsonl":  func(s *stateLog) { s.old(2); s.append(3) },
	"restarted.jsonl": func(s *stateLog) { s.append(2); s.old(1); s.append(2) },
	"tampered.jsonl": func(s *stateLog) {
		s.append(3)
		s.edit(func(b []byte) []byte {
			return bytes.Replace(b, []byte(`"reason":"queued 2"`), []byte(`"reason":"queued 9"`), 1)
		})
	},
	"deleted.jsonl": func(s *stateLog) {
		s.append(3)
		s.edit(func(b []byte) []byte {
			ls := bytes.SplitAfter(b, []byte("\n"))
			return bytes.Join(append(ls[:1:1], ls[2:]...), nil)
		})
	},
	"torn.jsonl":          func(s *stateLog) { s.append(2); s.tear() },
	"torn-appended.jsonl": func(s *stateLog) { s.append(2); s.tear(); s.append(1) },
}

// A stateLog is a runs.jsonl being made in a state folder of the test's
// own, and how many lines it has had.
type stateLog struct {
	t *testing.T
	d paths.Dirs
	n int
}

// path is the log's file.
func (s *stateLog) path() string { return filepath.Join(s.d.State, FileName) }

// old writes n lines as a skein before the chain wrote them: schema 1, no
// chain fields.
func (s *stateLog) old(n int) {
	s.t.Helper()
	for range n {
		s.n++
		line := fmt.Sprintf(`{"schema":1,"at":%q,"project":"acme","agent":"builder-2","action":"queued","reason":"queued %d","by":"hub"}`+"\n",
			s.at().Format(time.RFC3339), s.n)
		s.edit(func(b []byte) []byte { return append(b, line...) })
	}
}

// append writes n lines through Append.
func (s *stateLog) append(n int) {
	s.t.Helper()
	for range n {
		s.n++
		l := Line{At: s.at(), Project: "acme", Agent: "builder-2", Action: Queued, Reason: fmt.Sprintf("queued %d", s.n), By: "hub"}
		if err := Append(s.d, l); err != nil {
			s.t.Fatal(err)
		}
	}
}

// edit rewrites the file through change, as a person with an editor would.
func (s *stateLog) edit(change func([]byte) []byte) {
	s.t.Helper()
	b, err := os.ReadFile(s.path())
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		s.t.Fatal(err)
	}
	if err := os.WriteFile(s.path(), change(b), 0o600); err != nil {
		s.t.Fatal(err)
	}
}

// tear leaves the first half of a line at the end with no newline, as a
// crash in the middle of a write would.
func (s *stateLog) tear() {
	s.t.Helper()
	s.edit(func(b []byte) []byte { return append(b, `{"schema":2,"at":"2026-11-02T09:59:00Z","project":"ac`...) })
}

// at is the n-th line's time: one minute apart from 09:00.
func (s *stateLog) at() time.Time { return time.Date(2026, 11, 2, 9, s.n, 0, 0, time.UTC) }

// writeStates writes every fixture again, each made in a folder of its own.
func writeStates(t *testing.T) {
	t.Helper()
	if err := os.MkdirAll(statesDir, 0o750); err != nil {
		t.Fatal(err)
	}
	for name, recipe := range stateFixtures {
		s := &stateLog{t: t, d: paths.Dirs{State: t.TempDir()}}
		recipe(s)
		b, err := os.ReadFile(s.path())
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(statesDir, name), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}
