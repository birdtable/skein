package hooks

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// answered is a machine whose builder-2 is bound to session s1 with a
// transcript whose last text is answer ("" with bind false: no binding),
// and LastLinks's deps over it.
func answered(t *testing.T, answer string, bind bool) LinkDeps {
	t.Helper()
	d := paths.Dirs{State: isolate.TempDir(t)}
	if bind {
		if err := bound.Write(t.Context(), d, state.Binding{Project: "acme", Agent: "builder-2", SessionID: "s1", Transcript: "/sessions/s1.jsonl", At: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	return LinkDeps{Dirs: d, LastText: func(path string) string {
		if filepath.ToSlash(path) != "/sessions/s1.jsonl" {
			t.Errorf("read the transcript at %s, want the binding's", path)
		}
		return answer
	}}
}

// closeOf is the run log's line for a park of builder-2.
func closeOf() ledger.Line {
	exit := 0
	return ledger.Line{At: time.Date(2026, 10, 21, 8, 0, 0, 0, time.UTC), Project: "acme", Agent: "builder-2", Action: ledger.Parked, Reason: "idle at its prompt", By: "operator", Exit: &exit}
}

// logged is the run log's lines.
func logged(t *testing.T, d LinkDeps) []ledger.Line {
	t.Helper()
	ls, bad, err := ledger.Read(d.Dirs, "acme")
	if err != nil || bad != 0 {
		t.Fatalf("the run log: %d bad lines, %v", bad, err)
	}
	return ls
}

// TestLastLinks is #943's gate (G-602): a close writes the references in
// the session's last answer, its url and its #123, as a line ahead of the
// close's, with the session, the close's action and reason, and who closed
// it; the close's line is written as it was handed, and stays the agent's
// last. A session with no binding, or whose transcript reads no text,
// writes the close alone.
//
// What it costs when this fails: a page link an agent delivered to a person
// is gone with the session that parked before the person read it, or the
// links line, written after the close, reads as the agent's last action.
func TestLastLinks(t *testing.T) {
	t.Parallel()
	const answer = "The page is at https://example.com/pages/abc, and the fix is #123."
	for _, c := range []struct {
		name   string
		answer string
		bind   bool
		links  string
	}{
		{"ahead of the close", answer, true, "https://example.com/pages/abc #123 (last answer of the session that was parked: idle at its prompt)"},
		{"no binding", answer, false, ""},
		{"no text read", "", true, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			d := answered(t, c.answer, c.bind)
			if err := LastLinks(t.Context(), d, closeOf()); err != nil {
				t.Fatal(err)
			}
			ls := logged(t, d)
			last := ls[len(ls)-1]
			if last.Action != ledger.Parked || last.Reason != "idle at its prompt" || last.Exit == nil || *last.Exit != 0 || last.By != "operator" {
				t.Errorf("the last line is %+v, want the close as handed", last)
			}
			if c.links == "" {
				if len(ls) != 1 {
					t.Errorf("%d lines, want the close alone: %+v", len(ls), ls)
				}
				return
			}
			if len(ls) != 2 || ls[0].Action != ledger.LastLinks || ls[0].Reason != c.links || ls[0].Session != "s1" || ls[0].By != "operator" {
				t.Errorf("lines %+v, want the links line %q ahead of the close", ls, c.links)
			}
		})
	}
}

// TestAnAnswerWithNoLinkWritesNothing is #943's second gate: a last answer
// with no reference writes no line of its own, and an answer with one
// keeps only its references: none of its words reaches the run log, which
// every reader of the log may read (R6's neighbour: an answer may hold what
// was never meant to be kept).
//
// What it costs when this fails: the run log carries what an agent told a
// person, word for word, to every reader of it.
func TestAnAnswerWithNoLinkWritesNothing(t *testing.T) {
	t.Parallel()
	d := answered(t, "Nothing to link; the staging password is hunter2.", true)
	if err := LastLinks(t.Context(), d, closeOf()); err != nil {
		t.Fatal(err)
	}
	if ls := logged(t, d); len(ls) != 1 || ls[0].Action != ledger.Parked {
		t.Errorf("an answer with no link: %+v, want the close alone", ls)
	}
	d = answered(t, "Done, see #123; the staging password is hunter2.", true)
	if err := LastLinks(t.Context(), d, closeOf()); err != nil {
		t.Fatal(err)
	}
	for _, l := range logged(t, d) {
		if strings.Contains(l.Reason, "hunter2") || strings.Contains(l.Reason, "staging") || strings.Contains(l.Reason, "Done") {
			t.Errorf("the run log keeps the answer's words: %+v", l)
		}
	}
}
