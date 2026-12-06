package configrecord

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

const hashA, hashB = "0123456789ab", "ba9876543210"

func tokens(n int64) *int64 { return &n }

// A start's record keeps its source, the rule's reason, the context it
// carried and its run, one line per start, and reads back as written. A
// started file an older skein wrote, the bare hash, reads as a start whose
// source is unread, and a record appended after it reads after it.
//
// What it costs when this fails: the cost of a cold start (#349) is measured
// on starts that never said whether they were cold, or an upgrade makes every
// agent's last start unreadable.
func TestStartRecord(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, File), []byte(hashA+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	resume, err := Start(hashB, Resume, "resume: its session 3f2a is parked", tokens(41_000), 120_000, "run-1")
	if err != nil {
		t.Fatal(err)
	}
	fresh, err := Start(hashB, Fresh, "fresh: asked for with --fresh", nil, 120_000, "run-2")
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range []Record{resume, fresh} {
		if err := Append(dir, r); err != nil {
			t.Fatal(err)
		}
	}
	got, err := Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := []Record{
		{Hash: hashA, Source: Unread},
		{Hash: hashB, Source: Resume, Reason: "resume: its session 3f2a is parked", Context: tokens(41_000), Run: "run-1"},
		{Hash: hashB, Source: Fresh, Reason: "fresh: asked for with --fresh", Context: tokens(0), Run: "run-2"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("read back:\n got %s\nwant %s", show(got), show(want))
	}
	if last, err := Last(dir); err != nil || !reflect.DeepEqual(last, want[2]) {
		t.Errorf("Last = %s, %v", show([]Record{last}), err)
	}
	if _, err := Read(t.TempDir()); !errors.Is(err, ErrNone) {
		t.Errorf("no file: %v", err)
	}
}

// A fresh start carries no context, whatever its session held before, and a
// resume past resume_max is not recorded as a resume: the rule starts it
// fresh. A resume whose context could not be read is recorded as unread,
// never 0 (R5).
//
// What it costs when this fails: a cold start reads as one that carried its
// old context, so the measure of what a cold start costs reads it as cheap.
func TestFreshStartCarriesNothing(t *testing.T) {
	r, err := Start(hashA, Fresh, "fresh: it ended on its own", tokens(90_000), 120_000, "run-1")
	if err != nil || r.Context == nil || *r.Context != 0 {
		t.Errorf("fresh after 90k: %s, %v", show([]Record{r}), err)
	}
	if _, err := Start(hashA, Resume, "resume: its session is parked", tokens(130_000), 120_000, "run-1"); !errors.Is(err, ErrPastResumeMax) {
		t.Errorf("a resume past resume_max: %v", err)
	}
	if r, err := Start(hashA, Resume, "resume: its session is parked", nil, 120_000, "run-1"); err != nil || r.Context != nil {
		t.Errorf("a resume with its context unread: %s, %v", show([]Record{r}), err)
	}
	dir := t.TempDir()
	line := `{"hash":"` + hashA + `","source":"fresh","reason":"fresh: x","context":5}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, File), []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(dir); err == nil {
		t.Error("a fresh start that carried context was read")
	}
}

func show(rs []Record) string {
	out := ""
	for _, r := range rs {
		b, _ := r.line()
		out += string(b) + " "
	}
	return out
}
