package runlog

import (
	"errors"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A line whose write meets a file another seat moved is read again and
// written again and lands, within the retries, beside the other's line;
// past them it is refused, naming the tries; a write refused for another
// reason is never tried again.
//
// What it costs when this fails: a seat's NOW line is lost on a busy run
// log, or written over another seat's, or a refusal that is not a race (a
// branch's rule, no login) is hammered.
func TestALineThatMeetsAMovedLogIsReadAndWrittenAgainWithinItsRetries(t *testing.T) {
	t.Parallel()
	l := Entry{Repo: "acme/hq", Runs: "docs/runs", File: "docs/runs/2026-12-09.md", Text: "NOW (hub): x", Message: "runs: hub"}

	f := &FakeForge{Busy: 2}
	commit, err := Append(t.Context(), f, l, 2)
	if err != nil || f.Puts != 3 {
		t.Fatalf("two lines landing first: %q, %v after %d writes, want it on the third", commit, err, f.Puts)
	}
	if got, want := f.Files[l.File], "NOW (another): first\nNOW (another): first\nNOW (hub): x\n"; got != want {
		t.Errorf("the log reads %q, want %q", got, want)
	}

	f = &FakeForge{Busy: 5}
	if _, err := Append(t.Context(), f, l, 2); !errors.Is(err, spec.ErrRunLogMoved) || !strings.Contains(err.Error(), "3 tries") || f.Puts != 3 {
		t.Errorf("past the retries: %v after %d writes, want refused after 3", err, f.Puts)
	}

	f = &FakeForge{Refuse: errors.New("GitHub refused the run log's write: Repository rule violations found")}
	if _, err := Append(t.Context(), f, l, 2); err == nil || !strings.Contains(err.Error(), "rule violations") || f.Puts != 1 {
		t.Errorf("a refusal that is not a race: %v after %d writes, want it once, named", err, f.Puts)
	}

	for _, text := range []string{"NOW (hub): one\nNOW (lead): forged", " "} {
		if _, err := Append(t.Context(), &FakeForge{}, Entry{Repo: l.Repo, Runs: l.Runs, File: l.File, Text: text, Message: "runs"}, 2); err == nil {
			t.Errorf("line %q was written", text)
		}
	}
}
