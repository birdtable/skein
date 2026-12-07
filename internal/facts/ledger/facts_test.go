package ledger

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/fact"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// memStore is the index as the reader sees it: an offset, a state, and the
// facts noted, per file.
type memStore struct {
	at    int64
	state []byte
	f     fact.Facts
	notes int
	err   error // a read of the index that fails
}

func (m *memStore) Resume(context.Context, fact.FileID) (fact.Held, bool, error) {
	if m.err != nil {
		return fact.Held{}, false, m.err
	}
	return fact.Held{State: m.state, Offset: m.at}, m.state != nil, nil
}

func (m *memStore) Note(id fact.FileID, _ string, from, to int64, state []byte, f fact.Facts) {
	if id.Kind != fact.SourceRuns || from != m.at {
		panic(fmt.Sprintf("a note of kind %q from %d, held at %d", id.Kind, from, m.at))
	}
	m.at, m.state, m.notes = to, state, m.notes+1
	m.f.SkeinActions = append(m.f.SkeinActions, f.SkeinActions...)
	m.f.Sessions = append(m.f.Sessions, f.Sessions...)
	m.f.Work = append(m.f.Work, f.Work...)
	m.f.Outcomes = append(m.f.Outcomes, f.Outcomes...)
}

func fixture(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/ledger.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// fed is what a store holds after the log at path is fed once.
func fed(t *testing.T, s *memStore, path string) {
	t.Helper()
	if err := Feed(context.Background(), s, paths.Dirs{State: filepath.Dir(path)}, ""); err != nil {
		t.Fatal(err)
	}
}

func cold(t *testing.T, b []byte) fact.Facts {
	t.Helper()
	path := filepath.Join(t.TempDir(), FileName)
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	s := &memStore{}
	fed(t, s, path)
	return s.f
}

// Every ledger line is a skein_actions row, and a
// dispatch's ticket a work row on the session it went to: the one an agent
// runs when the note is sent, or the one its next start runs when it is
// down, or the run's own. A dispatch whose agent is refused is the
// ticket's refused outcome. A line that does not parse, or of another
// schema, is no fact.
//
// What it costs when this fails: a session's tokens are spent on no ticket
// the index can name, or on the wrong one.
func TestTheLedgerFactsOverTheFixtureAreGolden(t *testing.T) {
	f := cold(t, fixture(t))
	var b strings.Builder
	for _, part := range []any{f.SkeinActions, f.Sessions, f.Work, f.Outcomes} {
		v := reflect.ValueOf(part)
		for i := range v.Len() {
			line, err := json.Marshal(v.Index(i).Interface())
			if err != nil {
				t.Fatal(err)
			}
			fmt.Fprintf(&b, "%s %s\n", v.Index(i).Type().Name(), line)
		}
	}
	got, path := b.String(), "testdata/ledger.golden"
	if os.Getenv("SKEIN_GOLDEN") == "write" {
		if err := os.WriteFile(path, []byte(got), 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (SKEIN_GOLDEN=write go test writes it)", err)
	}
	if got != string(want) {
		t.Errorf("the ledger's facts changed; SKEIN_GOLDEN=write go test writes them again:\n%s", got)
	}
}

// The rules the golden holds, said plainly, so a golden written again over
// a mistake still fails here.
func TestADispatchIsWorkOnTheSessionItReached(t *testing.T) {
	f := cold(t, fixture(t))
	const s1, s3 = "11111111-1111-4111-8111-111111111111", "33333333-3333-4333-8333-333333333333"
	var got []string
	for _, w := range f.Work {
		if w.How != fact.Dispatch {
			t.Errorf("a ledger work row by %q", w.How)
		}
		got = append(got, w.Session+" "+w.Ticket)
	}
	want := []string{s1 + " acme/skein#12", s1 + " acme/skein#13", s3 + " acme/skein#14"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("work:\n got %q\nwant %q", got, want)
	}
	if len(f.Outcomes) != 1 || f.Outcomes[0].Ticket != "acme/skein#15" || f.Outcomes[0].Kind != fact.Refused {
		t.Errorf("outcomes: %+v", f.Outcomes)
	}
	if n := len(f.SkeinActions); n != 13 {
		t.Errorf("%d actions of the fixture's 13 good lines", n)
	}
	// a start or a resume that names its session makes it the agent's,
	// which a NOW line's work is put on; one that names none, nothing
	for _, s := range f.Sessions {
		if s.Kind != fact.Main || s.Project != "acme" || s.Agent == "" || s.ID == "" || s.StartedAt.IsZero() {
			t.Errorf("a session from the ledger: %+v", s)
		}
	}
	if len(f.Sessions) == 0 {
		t.Error("no start made its session an agent's")
	}
}

// The reader goes on from the index's offset and its own state, and
// says what one reading the whole log says, wherever it stopped, a torn
// line included: a line with no newline yet is read whole next time.
//
// The stops are the log's start, every line's end and one byte into every
// line, a counted 31 over the fixture's 15 lines, not each of its 2,340
// bytes: a stop inside a line goes on from that line's start,
// wherever in it the stop is, so one byte in reads as every other.
func TestALedgerReadOnFromItsStateReadsAsOneThatNeverStopped(t *testing.T) {
	b := fixture(t)
	want := cold(t, b)
	stops := []int{0, min(1, len(b))}
	for i, c := range b {
		if c == '\n' {
			stops = append(stops, i+1, min(i+2, len(b)))
		}
	}
	for _, n := range stops {
		r := NewReader()
		at, err := read(r, bytes.NewReader(b[:n]), 0)
		if err != nil {
			t.Fatal(err)
		}
		if at > int64(n) || bytes.IndexByte(b[at:n], '\n') >= 0 {
			t.Fatalf("fed %d bytes, held at %d", n, at)
		}
		got := r.Facts()
		state, err := r.State()
		if err != nil {
			t.Fatal(err)
		}
		q, err := ResumeReader(state)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := read(q, bytes.NewReader(b[at:]), at); err != nil {
			t.Fatal(err)
		}
		rest := q.Facts()
		got.SkeinActions = append(got.SkeinActions, rest.SkeinActions...)
		got.Sessions = append(got.Sessions, rest.Sessions...)
		got.Work = append(got.Work, rest.Work...)
		got.Outcomes = append(got.Outcomes, rest.Outcomes...)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("read on from %d:\n got %+v\nwant %+v", n, got, want)
		}
	}
}

// Feed goes on from the store's offset: a log fed half written, then
// whole, notes what one feed of the whole log notes.
func TestALedgerFedTwiceNotesWhatOneFeedNotes(t *testing.T) {
	b := fixture(t)
	path := filepath.Join(t.TempDir(), FileName)
	if err := os.WriteFile(path, b[:len(b)/2], 0o600); err != nil {
		t.Fatal(err)
	}
	s := &memStore{}
	fed(t, s, path)
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	fed(t, s, path)
	if !reflect.DeepEqual(s.f, cold(t, b)) || s.notes != 2 || s.at != int64(len(b)) {
		t.Errorf("fed twice, %d notes to %d:\n%+v", s.notes, s.at, s.f)
	}
}

// A log not there yet is nothing to note, and one read to its end is not
// noted again.
func TestALedgerWithNothingNewIsNotNoted(t *testing.T) {
	dir := t.TempDir()
	s := &memStore{}
	fed(t, s, filepath.Join(dir, FileName))
	path := filepath.Join(dir, FileName)
	if err := os.WriteFile(path, fixture(t), 0o600); err != nil {
		t.Fatal(err)
	}
	fed(t, s, path)
	fed(t, s, path)
	if s.notes != 1 {
		t.Errorf("%d notes of one log read once", s.notes)
	}
}

// A state of another version is read again from the log's start, and one
// the reader wrote resumes it.
func TestALedgerStateOfAnotherVersionIsNotResumed(t *testing.T) {
	if _, err := ResumeReader([]byte(`{"v":0,"agents":[]}`)); err == nil {
		t.Error("a state of version 0 resumed")
	}
	if _, err := ResumeReader([]byte("not a state")); err == nil {
		t.Error("a torn state resumed")
	}
	r := NewReader()
	r.Line([]byte(`{"schema":1,"at":"2026-10-21T09:00:00Z","project":"acme","agent":"hub","action":"started","session":"s1"}`), 0)
	state, err := r.State()
	if err != nil {
		t.Fatal(err)
	}
	q, err := ResumeReader(state)
	if err != nil {
		t.Fatal(err)
	}
	q.Line([]byte(`{"schema":1,"at":"2026-10-21T09:01:00Z","project":"acme","agent":"hub","action":"sent","ticket":"acme/skein#1"}`), 100)
	if w := q.Facts().Work; len(w) != 1 || w[0].Session != "s1" {
		t.Errorf("a resumed reader lost the session it ran: %+v", w)
	}
}

// The state holds at most MaxAgents agents, the least recently seen
// let go, so a machine's every throwaway stays under StateMax.
func TestALedgerStateIsBounded(t *testing.T) {
	r := NewReader()
	at := time.Date(2026, 10, 21, 9, 0, 0, 0, time.UTC)
	for i := range MaxAgents + 50 {
		line := fmt.Sprintf(`{"schema":1,"at":%q,"project":"acme","agent":"builder-%04d","action":"started","session":"%036d"}`,
			at.Add(time.Duration(i)*time.Second).Format(time.RFC3339), i, i)
		r.Line([]byte(line), int64(i))
	}
	if len(r.agents) != MaxAgents {
		t.Errorf("%d agents remembered", len(r.agents))
	}
	if _, ok := r.agents[[2]string{"acme", "builder-0000"}]; ok {
		t.Error("the least recently seen agent was kept")
	}
	state, err := r.State()
	if err != nil || len(state) > fact.StateMax {
		t.Errorf("a full state of %d bytes: %v", len(state), err)
	}
}

// A line past MaxLine is passed over whole, and the lines after it read.
func TestALedgerLinePastMaxLineIsPassedOver(t *testing.T) {
	long := `{"schema":1,"at":"2026-10-21T09:00:00Z","project":"acme","agent":"hub","action":"started","reason":"` + strings.Repeat("x", MaxLine) + `"}` + "\n"
	b := append([]byte(long), fixture(t)...)
	f := cold(t, b)
	if want := cold(t, fixture(t)); len(f.SkeinActions) != len(want.SkeinActions) {
		t.Errorf("%d actions after a long line, %d without it", len(f.SkeinActions), len(want.SkeinActions))
	}
	if got := f.SkeinActions[0].Offset; got != int64(len(long)) {
		t.Errorf("the first line after the long one at %d, not %d", got, len(long))
	}
}

// Decision 10: a ledger line's reason passes redact on its way to the
// index, as every free text the index holds does.
func TestALedgerReasonIsRedacted(t *testing.T) {
	secret := "AKIA" + strings.Repeat("Q", 16) // built here, so no scanner finds a key in the source
	f := cold(t, []byte(`{"schema":1,"at":"2026-10-21T09:00:00Z","project":"acme","agent":"hub","action":"failed","reason":"aws --key `+secret+`"}`+"\n"))
	if len(f.SkeinActions) != 1 || bytes.Contains([]byte(f.SkeinActions[0].Reason), []byte(secret)) {
		t.Errorf("the reason reached the index as %+v", f.SkeinActions)
	}
	// A-28: through the binary's shapes, so a GitHub Action's ghs_ token is
	// masked under gitleaks' id.
	token := "gh" + "s_" + strings.Repeat("A", 36)
	f = cold(t, []byte(`{"schema":1,"at":"2026-10-21T09:00:00Z","project":"acme","agent":"hub","action":"failed","reason":"push with `+token+`"}`+"\n"))
	if len(f.SkeinActions) != 1 || f.SkeinActions[0].Reason != "push with [redacted: github-app-token]" {
		t.Errorf("a ghs_ token reached the index as %+v", f.SkeinActions)
	}
}

// A ticket is a GitHub issue's or pull request's url, never a bare
// number with no repo.
func TestTicketOf(t *testing.T) {
	for text, want := range map[string]string{
		"https://github.com/acme/skein/issues/12":                                      "acme/skein#12",
		"see https://github.com/acme/skein/pull/7, then the next":                      "acme/skein#7",
		"https://github.com/acme/skein/issues/12#issuecomment-1 and 9":                 "acme/skein#12",
		"two: https://github.com/acme/a.b/issues/3 https://github.com/acme/c/issues/4": "acme/a.b#3",
		"#12":                                      "",
		"https://github.com/acme/skein/issues/0":   "",
		"https://github.com/acme/skein":            "",
		"https://example.com/acme/skein/issues/12": "",
		"": "",
	} {
		if got := TicketOf(text); got != want {
			t.Errorf("TicketOf(%q) = %q, want %q", text, got, want)
		}
	}
}

// The ledger's feeder passes a failed index read up and
// never takes it for nothing held: the feed returns the read's error and
// notes nothing, so nothing is read again from offset 0.
//
// What it costs when this fails: an index read that times out reads the
// whole ledger again as new, every time.
func TestEveryFeederPassesAResumeErrorUp(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runs.jsonl")
	if err := os.WriteFile(path, fixture(t), 0o600); err != nil {
		t.Fatal(err)
	}
	failed := errors.New("the index: context deadline exceeded")
	s := &memStore{err: failed}
	if err := Feed(context.Background(), s, paths.Dirs{State: filepath.Dir(path)}, ""); !errors.Is(err, failed) || s.notes != 0 {
		t.Errorf("the ledger's feed over a failed read: %v, %d notes; want the read's error and none", err, s.notes)
	}
	s.err = nil
	fed(t, s, path)
	if s.notes != 1 {
		t.Errorf("the read whole again noted %d", s.notes)
	}
}
