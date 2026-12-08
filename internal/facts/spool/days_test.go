package spool

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A day is listed once: its plain file while one is there, even beside the
// .gz it is being closed into, and its .gz once the plain file is gone. Any
// other file in the folder is no day.
//
// What it costs when this fails: a day being closed is read twice, its
// events counted twice, or a closed day is never read again.
func TestADayIsItsPlainFileOrElseItsGzip(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	for _, n := range []string{"2026-10-21.jsonl", "2026-10-21.jsonl.gz", "2026-10-20.jsonl.gz", "notes.txt"} {
		if err := os.WriteFile(filepath.Join(dir, n), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got, err := Days(dir)
	want := []string{filepath.Join(dir, "2026-10-20.jsonl.gz"), filepath.Join(dir, "2026-10-21.jsonl")}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("Days: %v %v, want %v", got, err, want)
	}
}
