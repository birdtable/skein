package runlog

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"testing"
	"time"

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

// A write that meets a failure that passes (an empty answer, a 5xx, a
// timeout) is tried again after a pause, three times more, and lands once:
// where the failed write had landed already, its line is found there and
// not written twice. A forge that never answers is refused after the
// pauses, saying the failure passes, so a caller can keep the line.
//
// What it costs when this fails: a NOW line is lost to one bad answer from
// GitHub, or written twice when the answer was lost and not the write.
func TestALineThatMeetsAFailureThatPassesIsWrittenOnceAfterPauses(t *testing.T) {
	t.Parallel()
	var paused []time.Duration
	l := Entry{Repo: "acme/hq", Runs: "docs/runs", File: "docs/runs/2026-12-09.md", Text: "NOW (hub): x", Message: "runs: hub",
		Pause: func(_ context.Context, d time.Duration) error { paused = append(paused, d); return nil }}

	f := &FakeForge{Flaky: 2}
	if _, err := Append(t.Context(), f, l, 2); err != nil || f.Puts != 3 || f.Files[l.File] != "NOW (hub): x\n" {
		t.Errorf("two failures that pass: %v after %d writes, log %q, want it once on the third", err, f.Puts, f.Files[l.File])
	}
	if !slices.Equal(paused, Pauses()[:2]) {
		t.Errorf("paused %v, want %v", paused, Pauses()[:2])
	}

	f = &FakeForge{Flaky: 1, Landed: true}
	if _, err := Append(t.Context(), f, l, 2); err != nil || f.Files[l.File] != "NOW (hub): x\n" {
		t.Errorf("a write that landed and lost its answer: %v, log %q, want the line once", err, f.Files[l.File])
	}

	paused = nil
	f = &FakeForge{Flaky: 99}
	if _, err := Append(t.Context(), f, l, 2); !errors.Is(err, spec.ErrRunLogTransient) {
		t.Errorf("a forge that never answers: %v", err)
	}
	if f.Puts != 4 || len(paused) != 3 || f.Files[l.File] != "" {
		t.Errorf("a forge that never answers: %d writes, pauses %v, log %q, want 4 writes after 3 pauses and nothing written", f.Puts, paused, f.Files[l.File])
	}

	l.Once = true
	f = &FakeForge{Flaky: 99}
	if _, err := Append(t.Context(), f, l, 2); !errors.Is(err, spec.ErrRunLogTransient) || f.Puts != 1 {
		t.Errorf("a kept line met in passing: %v after %d writes, want it once, with no pause", err, f.Puts)
	}
}

// A day's log of 200 KB, past what the contents API takes, takes one more
// line in one write on top of the commit it was read at; where another
// line lands first the whole log is read again and the line rides on top,
// the other's kept, and no old text is sent back.
//
// What it costs when this fails: a busy day's log stops taking lines at
// about 136 KB, or a line sent over a log that moved drops another's.
func TestABigDayLogTakesALineInOneWriteAndAMovedOneIsReadAgain(t *testing.T) {
	t.Parallel()
	l := Entry{Repo: "acme/hq", Runs: "docs/runs", File: "docs/runs/2026-12-09.md", Text: "NOW (hub): x", Message: "runs: hub"}
	big := strings.Repeat("NOW (builder-2): filler of a day's log, one line of it\n", 200<<10/55)
	if len(big) < 200_000 {
		t.Fatalf("the log is %d bytes, want 200 KB", len(big))
	}

	f := &FakeForge{Files: map[string]string{l.File: big}}
	if _, err := Append(t.Context(), f, l, 2); err != nil || f.Puts != 1 || f.Files[l.File] != big+"NOW (hub): x\n" {
		t.Fatalf("a 200 KB log: %v after %d writes, want one on top of what was read", err, f.Puts)
	}

	f = &FakeForge{Files: map[string]string{l.File: big}, Busy: 1}
	if _, err := Append(t.Context(), f, l, 2); err != nil || f.Puts != 2 || f.Files[l.File] != big+"NOW (another): first\nNOW (hub): x\n" {
		t.Errorf("a moved 200 KB log: %v after %d writes, want it read again and written on top of the other's line", err, f.Puts)
	}
}

// fullForge is a forge that reads no log past spec.RunLogMost, as the real
// one refuses it.
type fullForge struct{ *FakeForge }

func (f fullForge) RunLog(ctx context.Context, repo, file, commit string) (spec.RunLogFile, error) {
	got, err := f.FakeForge.RunLog(ctx, repo, file, commit)
	if len(got.Text) > spec.RunLogMost {
		return got, fmt.Errorf("%s is %d bytes: %w", file, len(got.Text), spec.ErrRunLogFull)
	}
	return got, err
}

// A line that would take a day's log past what the forge reads, or meets one
// already past it, goes to the day's further file, _02 and then _03, and is
// the newest NOW line read.
//
// What it costs when this fails: a busy day's log takes no line after it is
// full, or a seat's newest line is read from the full file, hours old.
func TestAFullDayLogGoesOnInAFurtherFile(t *testing.T) {
	t.Parallel()
	const day, second, third = "docs/runs/2026-12-09.md", "docs/runs/2026-12-09_02.md", "docs/runs/2026-12-09_03.md"
	l := Entry{Repo: "acme/hq", Runs: "docs/runs", File: day, Text: "NOW (hub): x", Message: "runs: hub"}
	full := strings.Repeat("x", spec.RunLogMost-5) + "\n"

	f := &FakeForge{Files: map[string]string{day: full}}
	if _, err := Append(t.Context(), f, l, 2); err != nil || f.Files[day] != full || f.Files[second] != "NOW (hub): x\n" {
		t.Fatalf("a line past the limit: %v; %s holds %q", err, second, f.Files[second])
	}

	past := strings.Repeat("x", spec.RunLogMost+1)
	f = &FakeForge{Files: map[string]string{day: past, second: past}}
	var wrote string
	l.Wrote = func(file string) { wrote = file }
	if _, err := Append(t.Context(), fullForge{f}, l, 2); err != nil || f.Files[third] != "NOW (hub): x\n" || wrote != third {
		t.Fatalf("two full files: %v; wrote %q, %s holds %q", err, wrote, third, f.Files[third])
	}

	logs := Fake{Logs: map[string]string{day: "NOW (hub): old\n", second: "NOW (hub): new\n"}}
	files := []string{day, second}
	got, ok, err := Now(t.Context(), logs, files, "hub")
	if err != nil || !ok || got.File != path.Join("docs", "runs", "2026-12-09_02.md") {
		t.Errorf("the newest line: %+v, %v, %v; want it from %s", got, ok, err, second)
	}
	if newest := Newest(files, "docs/runs", ""); newest != second {
		t.Errorf("the newest log is %q, want %q", newest, second)
	}
}

// A write that landed and lost its answer, or a kept line whose earlier try
// landed, is not written again in a further file once the day's log has grown
// past what the forge writes.
//
// What it costs when this fails: a seat's line is in the day's log twice, the
// second time as its newest, hours later.
func TestALineAFullDayLogHoldsIsNotWrittenAgain(t *testing.T) {
	t.Parallel()
	const day, second = "docs/runs/2026-12-09.md", "docs/runs/2026-12-09_02.md"
	past := strings.Repeat("x", spec.RunLogMost+1) + "\n"
	l := Entry{Repo: "acme/hq", Runs: "docs/runs", File: day, Text: "NOW (hub): x", Message: "runs: hub"}

	f := &FakeForge{Flaky: 1, Landed: true}
	l.Pause = func(context.Context, time.Duration) error { f.Files[day] += past; return nil }
	if _, err := Append(t.Context(), fullForge{f}, l, 2); err != nil || f.Puts != 1 || f.Files[second] != "" {
		t.Errorf("a landed write, then a full log: %v after %d writes, %s holds %q", err, f.Puts, second, f.Files[second])
	}

	l.Once = true
	f = &FakeForge{Files: map[string]string{day: l.Text + "\n" + past}}
	if _, err := AppendAll(t.Context(), fullForge{f}, l, []string{l.Text, "NOW (hub): y"}, 2); err != nil || f.Files[second] != "NOW (hub): y\n" {
		t.Errorf("a kept line a full log holds: %v; %s holds %q, want the other line alone", err, second, f.Files[second])
	}
}
