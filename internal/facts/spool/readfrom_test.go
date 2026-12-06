package spool

import (
	"compress/gzip"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// dayLine is one made-up spool line, numbered n, with its newline.
func dayLine(n int) string {
	return fmt.Sprintf(`{"v":1,"id":"e%02d","ts":"2026-11-02T09:%02d:00Z","project":"acme","kind":"tool.before","src":"hook"}`, n, n) + "\n"
}

// appendDay writes s at the end of path.
func appendDay(t *testing.T, path, s string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600) //nolint:gosec // the test's own file
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(s); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

// A reader that reads on from the offset it was last given returns every
// line of the day once: never one twice, never a torn tail, and the torn
// line whole once its writer ends it. Each line comes with the offset it
// starts at, and a read from the start of a day closed into .gz since
// reads the same lines at the same offsets (12.5 point 4; 6.2, Stream).
//
// What it costs when this fails: a stream sends an event twice or loses
// one on reconnect, or a feeder keys a row to the wrong line.
func TestReadFrom(t *testing.T) {
	path := filepath.Join(t.TempDir(), "2026-11-02.jsonl")
	appendDay(t, path, dayLine(1)+dayLine(2)+"\n"+dayLine(3))
	seen := map[string]int{}
	note := func(read string, ls []Line) {
		raw, _ := os.ReadFile(path) //nolint:gosec // the test's own file
		for _, l := range ls {
			e, err := l.Event()
			if err != nil {
				t.Fatalf("line at %d: %v", l.Offset, err)
			}
			if seen[e.ID] > 0 {
				t.Errorf("the %s read returned line %s again, at offset %d", read, e.ID, l.Offset)
			}
			seen[e.ID]++
			if !strings.HasPrefix(string(raw[l.Offset:]), string(l.Raw)+"\n") {
				t.Errorf("line %s's offset %d is not where it starts", e.ID, l.Offset)
			}
		}
	}

	lines, next, err := ReadFrom(path, 0)
	if err != nil || len(lines) != 3 {
		t.Fatalf("the first read: %d lines, next %d, %v", len(lines), next, err)
	}
	note("first", lines)

	// a torn tail: the writer has not ended its line
	torn := dayLine(4)
	appendDay(t, path, torn[:40])
	lines, again, err := ReadFrom(path, next)
	note("second", lines)
	if err != nil || len(lines) != 0 || again != next {
		t.Fatalf("a read with a torn tail: %d lines, next %d (want %d), %v", len(lines), again, next, err)
	}

	// the writer ends it and writes one more
	appendDay(t, path, torn[40:]+dayLine(5))
	lines, next, err = ReadFrom(path, again)
	note("third", lines)
	if err != nil || len(lines) != 2 || lines[0].Offset != again {
		t.Fatalf("the third read: %d lines, %v", len(lines), err)
	}
	if st, err := os.Stat(path); err != nil || next != st.Size() {
		t.Errorf("after the whole day, next is %d, want its size (%v)", next, err)
	}
	if lines, end, err := ReadFrom(path, next); err != nil || len(lines) != 0 || end != next {
		t.Errorf("a read at the end: %d lines, next %d, %v", len(lines), end, err)
	}
	for id, n := range seen {
		if n != 1 {
			t.Errorf("line %s was read %d times", id, n)
		}
	}
	if len(seen) != 5 {
		t.Errorf("%d lines read of 5: %v", len(seen), seen)
	}

	// the day is closed into .gz: the same offsets read on
	b, _ := os.ReadFile(path)         //nolint:gosec // the test's own file
	f, err := os.Create(path + ".gz") //nolint:gosec // the test's own file
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	_, _ = gz.Write(b)
	if err := errors.Join(gz.Close(), f.Close(), os.Remove(path)); err != nil {
		t.Fatal(err)
	}
	if lines, end, err := ReadFrom(path, again); err != nil || len(lines) != 2 || lines[0].Offset != again || end != next {
		t.Errorf("the closed day from the same offset: %d lines, next %d (want %d), %v", len(lines), end, next, err)
	}

	// an offset past the day's end is not this day's
	if _, _, err := ReadFrom(path, next+1); !errors.Is(err, ErrPastEnd) {
		t.Errorf("an offset past the end: %v", err)
	}
}
