package runlog

import (
	"context"
	"errors"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/fact"
	"github.com/birdtable/skein/internal/kernel/spec"
)

type memStore struct {
	state map[uint64][]byte
	f     fact.Facts
	notes int
	err   error // a read of the index that fails
}

func (m *memStore) Resume(_ context.Context, id fact.FileID) (fact.Held, bool, error) {
	if m.err != nil {
		return fact.Held{}, false, m.err
	}
	s, ok := m.state[id.Ino]
	return fact.Held{State: s}, ok, nil
}

func (m *memStore) Note(id fact.FileID, _ string, from, to int64, state []byte, f fact.Facts) {
	if id.Kind != fact.SourceRunLog || from != 0 || to != 0 {
		panic("a run log noted as another kind, or at an offset")
	}
	m.state[id.Ino], m.notes = state, m.notes+1
	m.f.RunNows = append(m.f.RunNows, f.RunNows...)
	m.f.Outcomes = append(m.f.Outcomes, f.Outcomes...)
}

var at = time.Date(2026, 10, 21, 9, 0, 0, 0, time.UTC)

func bl(text string, at time.Time) spec.Blamed { return spec.Blamed{Text: text, At: at} }

func reading() Reading {
	return Reading{Project: "acme", Repo: "acme/hq", Agents: map[string]string{"builder-2": "acme/shop", "e2e": "acme/shop", "hub": "acme/hq"},
		Repos: map[string]string{"shop": "acme/shop", "hq": "acme/hq", "shop-web": "acme/shop-web"}, Rules: Rules(DefaultVerdicts)}
}

// A run log's NOW lines are each agent's, with the
// first ticket each names, and its verdicts the tickets' outcomes, each at
// the time its commit landed. A ticket is a url, owner/repo#N, a repo's
// name#N or a bare #N in the agent's repo; one it can't place is passed
// over. A line marked process:, a waiting verdict, and a line with no time
// say nothing. A hyphen in a ticket's repo never ends the ticket.
//
// What it costs when this fails: the index puts an agent's work on a
// ticket it never named, or a proof on no ticket.
func TestARunLogsLinesAreNowLinesAndOutcomes(t *testing.T) {
	lines := []spec.Blamed{
		bl("# 2026-10-21", at),
		bl("NOW (builder-2): #41, the cache (see web#3)", at),
		bl("- NOW (hub): https://github.com/acme/hq/issues/12 then hq#13", at.Add(time.Minute)),
		bl("NOW (builder-2): nothing yet", at.Add(2*time.Minute)),
		bl("NOW (hub): process: the queue", at),
		bl("E2E (e2e): proven shop#41 at 3f2a9c1 — checkout, 14 steps", at.Add(3*time.Minute)),
		bl("E2E (e2e): failed #42 — the login 500s", at.Add(4*time.Minute)),
		bl("E2E (e2e): waiting #43", at.Add(5*time.Minute)),
		bl("E2E (e2e): proven shop-web#471 at 9b8c7d6-the note", at.Add(6*time.Minute)),
		bl("NOW (builder-2): #44", time.Time{}),
	}
	f := reading().Facts("docs/runs/2026-10-21.md", lines)
	var nows []string
	for _, n := range f.RunNows {
		nows = append(nows, n.Agent+" "+n.Ticket+" "+n.At.Format("15:04"))
		if n.Project != "acme" || n.Offset == 0 {
			t.Errorf("a NOW line: %+v", n)
		}
	}
	want := []string{"builder-2 acme/shop#41 09:00", "hub acme/hq#12 09:01", "builder-2  09:02"}
	if !reflect.DeepEqual(nows, want) {
		t.Errorf("NOW lines:\n got %q\nwant %q", nows, want)
	}
	var outs []string
	for _, o := range f.Outcomes {
		outs = append(outs, o.Ticket+" "+o.Kind+" "+o.Ref+" "+o.At.Format("15:04"))
	}
	want = []string{"acme/shop#41 proven 3f2a9c1 09:03", "acme/shop#42 failed_gate acme/hq:docs/runs/2026-10-21.md 09:04",
		"acme/shop-web#471 proven 9b8c7d6 09:06"}
	if !reflect.DeepEqual(outs, want) {
		t.Errorf("outcomes:\n got %q\nwant %q", outs, want)
	}
}

// The project's own verdict form replaces the E2E
// role's, and a line it does not match is no outcome.
func TestAProjectsOwnVerdictFormIsTheOneRead(t *testing.T) {
	r := reading()
	r.Rules = Rules([]VerdictRule{{Match: `^QA signed off (?P<ticket>\S+)`, Outcome: "proven"}})
	f := r.Facts("docs/runs/x.md", []spec.Blamed{
		bl("QA signed off acme/shop#7", at),
		bl("E2E (e2e): proven shop#41 at 3f2a9c1", at),
	})
	if len(f.Outcomes) != 1 || f.Outcomes[0].Ticket != "acme/shop#7" || f.Outcomes[0].Kind != "proven" {
		t.Errorf("outcomes: %+v", f.Outcomes)
	}
	r.Rules = Rules(nil)
	if f := r.Facts("docs/runs/x.md", []spec.Blamed{bl("E2E (e2e): proven shop#41", at)}); len(f.Outcomes) != 0 {
		t.Errorf("verdicts = [] read %+v", f.Outcomes)
	}
}

// A run log is read again only when its blob changed, and then whole: an
// edit in place is read, and one feed with nothing new notes nothing.
func TestARunLogIsReadAgainOnlyWhenItChanged(t *testing.T) {
	src := Fake{Logs: map[string]string{"docs/runs/2026-10-21.md": "NOW (hub): #12\n", "docs/runs/2026-10-20.md": "NOW (hub): #11\n"}, At: at}
	s := &memStore{state: map[uint64][]byte{}}
	ctx := context.Background()
	for range 2 {
		if err := FeedLogs(ctx, s, src, reading()); err != nil {
			t.Fatal(err)
		}
	}
	if s.notes != 2 || len(s.f.RunNows) != 2 {
		t.Fatalf("two logs fed twice: %d notes, %+v", s.notes, s.f.RunNows)
	}
	src.Logs["docs/runs/2026-10-21.md"] = "NOW (hub): #13\n"
	if err := FeedLogs(ctx, s, src, reading()); err != nil {
		t.Fatal(err)
	}
	if s.notes != 3 || len(s.f.RunNows) != 3 || s.f.RunNows[2].Ticket != "acme/hq#13" {
		t.Errorf("an edit: %d notes, %+v", s.notes, s.f.RunNows)
	}
	if IDOf("acme/hq", "a.md", 0).Ino == IDOf("acme/shop", "a.md", 0).Ino {
		t.Error("two repos' logs of one name are one source")
	}
}

// A ticket is placed in a repo or passed over: a url's, owner/repo#N, a
// name the project's repos have, or a bare #N in the agent's repo, and
// never #0.
func TestTicket(t *testing.T) {
	r := reading()
	for _, c := range []struct{ agent, text, want string }{
		{"builder-2", "#41, then #42", "acme/shop#41"},
		{"hub", "#41", "acme/hq#41"},
		{"nobody", "#41 and hq#3", "acme/hq#3"},
		{"builder-2", "https://github.com/acme/other/pull/7", "acme/other#7"},
		{"builder-2", "acme/other#8", "acme/other#8"},
		{"builder-2", "unknown#9", ""},
		{"builder-2", "#0 and acme/shop#0", ""},
		{"builder-2", "a#b #c", ""},
		{"builder-2", "", ""},
	} {
		if got := r.Ticket(c.agent, c.text); got != c.want {
			t.Errorf("Ticket(%q, %q) = %q, want %q", c.agent, c.text, got, c.want)
		}
	}
}

// The run log's reader never panics on any line, and what it reads is a
// NOW line naming its agent or an outcome on a placed ticket.
func FuzzRunLogFacts(f *testing.F) {
	f.Add("NOW (builder-2): #41, the cache (see web#3)\nE2E (e2e): proven shop#41 at 3f2a9c1 — ok\nE2E (e2e): failed #42")
	f.Add("- NOW (hub): https://github.com/acme/hq/issues/12\nNOW (hub): process: x")
	placed := regexp.MustCompile(`^[\w.-]+/[\w.-]+#[1-9]\d*$`)
	at := time.Date(2026, 10, 21, 9, 0, 0, 0, time.UTC)
	f.Fuzz(func(t *testing.T, s string) {
		var lines []spec.Blamed
		for _, l := range strings.Split(s, "\n") {
			lines = append(lines, bl(l, at))
		}
		got := reading().Facts("docs/runs/2026-10-21.md", lines)
		for _, n := range got.RunNows {
			if n.Agent == "" || (n.Ticket != "" && !placed.MatchString(n.Ticket)) {
				t.Errorf("%q: a NOW line %+v", s, n)
			}
		}
		for _, o := range got.Outcomes {
			if !placed.MatchString(o.Ticket) || o.Ref == "" || !slices.Contains(formation.VerdictOutcomes, o.Kind) {
				t.Errorf("%q: an outcome %+v", s, o)
			}
		}
	})
}

// The run logs' feeder passes a failed index read up and
// never takes it for nothing held: the feed returns the read's error and
// notes nothing, so no log is blamed and read again whole.
//
// What it costs when this fails: an index read that times out reads every
// run log again through git blame, every round.
func TestEveryFeederPassesAResumeErrorUp(t *testing.T) {
	src := Fake{Logs: map[string]string{"docs/runs/2026-10-21.md": "NOW (hub): #12\n"}, At: at}
	failed := errors.New("the index: context deadline exceeded")
	s := &memStore{state: map[uint64][]byte{}, err: failed}
	if err := FeedLogs(context.Background(), s, src, reading()); !errors.Is(err, failed) || s.notes != 0 {
		t.Errorf("the run logs' feed over a failed read: %v, %d notes; want the read's error and none", err, s.notes)
	}
	s.err = nil
	if err := FeedLogs(context.Background(), s, src, reading()); err != nil || s.notes != 1 {
		t.Errorf("the read whole again: %v, %d notes", err, s.notes)
	}
}
