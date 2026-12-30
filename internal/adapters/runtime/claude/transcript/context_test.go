package transcript

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// homeWith is a config home whose projects folder holds dir's transcript
// session, its last reply's context ctx, after pad bytes of a hole.
func homeWith(t *testing.T, dir, session string, ctx int, pad int64) string {
	t.Helper()
	home := isolate.TempDir(t)
	folder := Dir(home, dir)
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	end := `{"type":"assistant","timestamp":"2026-10-21T12:00:00Z","sessionId":"` + session + `","message":{"id":"a","model":"claude-opus-5-5","role":"assistant","usage":{"input_tokens":` + strconv.Itoa(ctx) + `}}}` + "\n" +
		strings.Repeat(`{"type":"user","timestamp":"2026-10-21T12:00:01Z","message":{"role":"user","content":[{"type":"tool_result","content":"`+strings.Repeat("y", 900)+`"}]}}`+"\n", 50)
	f, err := os.Create(filepath.Join(folder, session+".jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteAt([]byte("\n"+end), pad); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return home
}

// An agent's context is read from its transcript's end, through ReadTail,
// whose own test holds a 700 MB transcript to 1 MB of reading: here the
// figure from such a transcript is the last reply's.
//
// What it costs when this fails: status on a fleet whose lead has run for
// weeks shows no context, or one from the wrong reply.
func TestAContextIsReadFromTheEndOfA700MBTranscript(t *testing.T) {
	t.Parallel()
	dir := "/acme/agents/hub"
	home := homeWith(t, dir, "s1", 120403, 700<<20)
	got := ContextOf([]string{home}, spec.ContextAsk{Agent: "hub", Dir: dir, Session: "s1"}, time.Now())
	if got.Agent != "hub" || got.Context == nil || *got.Context != 120403 || got.Unread != "" {
		t.Fatalf("got %+v, want hub's context 120403", got)
	}
}

// Agents that share a dir share its transcripts folder. An agent with
// no session of its own reads no context from the other's transcript, and an
// agent with one reads its own even when the other's is newer.
//
// What it costs when this fails: status shows a not-started agent another
// session's figure, over its limit, and a park or a wake follows from it.
func TestAgentsSharingADirReadTheirOwnContext(t *testing.T) {
	t.Parallel()
	dir := "/acme/agents/shared"
	home := homeWith(t, dir, "orchestrator-s", 362331, 0)
	other := homeWith(t, dir, "reviewer-s", 1200, 0)
	folder := Dir(home, dir)
	b, err := os.ReadFile(filepath.Join(Dir(other, dir), "reviewer-s.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "reviewer-s.jsonl"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := os.Chtimes(filepath.Join(folder, "reviewer-s.jsonl"), now, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	homes := []string{home}
	both := []string{"orchestrator-s", "reviewer-s"}
	if got := ContextOf(homes, spec.ContextAsk{Agent: "builder", Dir: dir, Others: both}, now); got.Context != nil {
		t.Errorf("an agent that never ran reads %d from another's session", *got.Context)
	}
	if got := ContextOf(homes, spec.ContextAsk{Agent: "orchestrator", Dir: dir, Session: "orchestrator-s", Others: both}, now); got.Context == nil || *got.Context != 362331 {
		t.Errorf("the orchestrator reads %+v, want its own 362331 though the reviewer's is newer", got)
	}
	if got := ContextOf(homes, spec.ContextAsk{Agent: "hub", Dir: dir}, now); got.Context == nil {
		t.Error("with no other agent the newest transcript is still read")
	}
}

// An agent with no transcript, one that holds no reply, or a session whose
// own transcript is not there beside another, has no context: nil, never 0,
// and Unread says which.
//
// What it costs when this fails: status and --json say 0 of the limit for
// an agent whose context nobody read, and a lead parks or wakes on it.
func TestNoTranscriptIsUnreadNeverZero(t *testing.T) {
	t.Parallel()
	dir := "/acme/agents/hub"
	home := isolate.TempDir(t)
	got := ContextOf([]string{home}, spec.ContextAsk{Agent: "hub", Dir: dir}, time.Now())
	if got.Context != nil || got.Unread != "no transcript in its folders" {
		t.Errorf("no transcript: %+v", got)
	}
	if err := os.MkdirAll(Dir(home, dir), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(Dir(home, dir), "s1.jsonl"), []byte(`{"type":"user","timestamp":"2026-10-21T12:00:00Z","message":{"role":"user","content":"go"}}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got = ContextOf([]string{home}, spec.ContextAsk{Agent: "hub", Dir: dir}, time.Now())
	if got.Context != nil || got.Unread != "no reply in its transcripts" {
		t.Errorf("a transcript with no reply: %+v", got)
	}
	other := homeWith(t, dir, "s1", 5000, 0)
	got = ContextOf([]string{other}, spec.ContextAsk{Agent: "hub", Dir: dir, Session: "s9"}, time.Now())
	if got.Context != nil || got.Unread != "no transcript of its session s9 in its folders" {
		t.Errorf("a session whose transcript is not there, beside another's: %+v", got)
	}
}

// The context answer carries, where asked, the mode the session was last
// seen in and the last text of its bound transcript, which the plan's
// warnings and a stop's ledger line read through skein-engine; a binding
// with no transcript says so, never a guess.
//
// What it costs when this fails: the plan warns of no held message where
// Claude holds one, or a stop's links are lost, and the CLI reads the
// transcript itself again.
func TestTheContextAnswerCarriesTheModeAndTheLastText(t *testing.T) {
	t.Parallel()
	dir := "/acme/agents/hub"
	home := homeWith(t, dir, "s1", 1200, 0)
	path := filepath.Join(Dir(home, dir), "s1.jsonl")
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString(`{"type":"user","timestamp":"2026-10-21T12:59:00Z","sessionId":"s1","permissionMode":"acceptEdits","message":{"role":"user","content":"go"}}` + "\n" +
		`{"type":"assistant","timestamp":"2026-10-21T13:00:00Z","sessionId":"s1","message":{"id":"b","model":"claude-opus-5-5","role":"assistant","content":[{"type":"text","text":"Opened https://example.com/pull/7"}]}}` + "\n")
	if cerr := f.Close(); err != nil || cerr != nil {
		t.Fatal(err, cerr)
	}
	q := spec.ContextAsk{Agent: "hub", Dir: dir, Session: "s1", Binding: &spec.Binding{Transcript: path}, Mode: true, LastText: true}
	got := ContextOf([]string{home}, q, time.Now())
	if got.Mode != "acceptEdits" || got.ModeUnread != "" || got.LastText != "Opened https://example.com/pull/7" || got.LastUnread != "" {
		t.Fatalf("got %+v, want mode acceptEdits and the last text", got)
	}
	if plain := ContextOf([]string{home}, spec.ContextAsk{Agent: "hub", Dir: dir, Session: "s1"}, time.Now()); plain.Mode != "" || plain.LastText != "" {
		t.Fatalf("got %+v unasked, want neither", plain)
	}
	if none := ContextOf([]string{home}, spec.ContextAsk{Agent: "hub", Dir: dir, LastText: true}, time.Now()); none.LastText != "" || none.LastUnread == "" {
		t.Fatalf("got %+v with no binding, want the last text unread", none)
	}
}

// A context read through the memo is not read again from a transcript that
// stands still, and is from one that grew, was written again or is new. A
// file changed just before the read is read the next time too.
//
// What it costs when this fails: each round reads the end of every agent's
// transcript again, of the ones that are off too, or a context stands still
// while its session goes on.
func TestATranscriptThatStandsStillIsReadOnce(t *testing.T) {
	t.Parallel()
	dir := "/acme/agents/hub"
	home := homeWith(t, dir, "s1", 120403, 0)
	path := filepath.Join(Dir(home, dir), "s1.jsonl")
	old := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	m := &Rises{}
	write := func(from, to string, at time.Time) {
		t.Helper()
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(strings.Replace(string(b), from, to, 1)), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	want := func(what string, n int) {
		t.Helper()
		got := Reader{Rises: m}.ContextOf([]string{home}, spec.ContextAsk{Agent: "hub", Dir: dir, Session: "s1"}, time.Now())
		if got.Context == nil || *got.Context != n {
			t.Fatalf("%s: %+v, want %d", what, got, n)
		}
	}
	write("", "", old)
	want("the first read", 120403)
	write("120403", "120404", old) // no size nor time tells: only a read would find it
	want("a file that stands still", 120403)
	write("120404", "120405", old.Add(time.Minute))
	want("a file changed since", 120405)
	now := time.Now()
	write("120405", "120406", now)
	want("a file changed just now", 120406)
	write("120406", "120407", now)
	want("the same file, its time the same, once more", 120407)
}

// A session just started has no reply yet, and an earlier one's transcript
// stands beside its own.
//
// What it costs when this fails: a fresh agent is warned, and its lead told,
// that it is over its limit by the figure of the session before it.
func TestASessionIsNeverReadByTheOneBeforeIt(t *testing.T) {
	t.Parallel()
	dir := "/acme/agents/builder"
	home := homeWith(t, dir, "parked-s", 358555, 0)
	own := filepath.Join(Dir(home, dir), "fresh-s.jsonl")
	if err := os.WriteFile(own, []byte(`{"type":"user"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := os.Chtimes(own, now, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if got := ContextOf([]string{home}, spec.ContextAsk{Agent: "builder", Dir: dir, Session: "fresh-s"}, now); got.Context != nil || got.Rise != nil {
		t.Errorf("a session with no reply reads %+v, want unread", got)
	}
}
