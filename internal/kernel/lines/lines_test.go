package lines

import (
	"strings"
	"testing"
)

type got struct {
	line string
	off  int64
}

func read(t *testing.T, s string, from int64, maxLine int) ([]got, int64, int) {
	t.Helper()
	var out []got
	next, skipped, err := From(strings.NewReader(s), from, maxLine, func(b []byte, off int64) {
		out = append(out, got{string(b), off})
	})
	if err != nil {
		t.Fatal(err)
	}
	return out, next, skipped
}

// #3550: whole lines come with their offsets, a torn last line is left for
// the next read and next stays at its start.
//
// What it costs when this fails: a line half written when the log was read
// is parsed as a broken line and never read again whole.
func TestWholeLinesFromAnOffsetAndATornLastLineWaits(t *testing.T) {
	t.Parallel()
	out, next, skipped := read(t, "ab\n\ncd\nef", 10, 32)
	want := []got{{"ab", 10}, {"", 13}, {"cd", 14}}
	if len(out) != len(want) || skipped != 0 || next != 17 {
		t.Fatalf("%v next %d skipped %d", out, next, skipped)
	}
	for i := range want {
		if out[i] != want[i] {
			t.Errorf("line %d: %v, want %v", i, out[i], want[i])
		}
	}
}

// #3550: a line past the cap is passed over and counted, and the read goes
// on past it at the right offsets.
//
// What it costs when this fails: one long line ends the read of the whole
// log, or the lines after it carry the wrong offsets and are read twice.
func TestALinePastTheCapIsPassedOverAndCounted(t *testing.T) {
	t.Parallel()
	out, next, skipped := read(t, "ok\n"+strings.Repeat("x", 33)+"\nyes\n", 0, 32)
	if skipped != 1 || len(out) != 2 || out[1] != (got{"yes", 37}) || next != 41 {
		t.Errorf("%v next %d skipped %d", out, next, skipped)
	}
	out, _, skipped = read(t, strings.Repeat("y", 32)+"\n", 0, 32)
	if skipped != 0 || len(out) != 1 {
		t.Errorf("a line of exactly the cap: %v skipped %d", out, skipped)
	}
}
