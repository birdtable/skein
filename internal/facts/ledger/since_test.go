package ledger

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// chainOf is a log of k lines Append chained, in a folder of the test's
// own, and its lines as read back.
func chainOf(t *testing.T, k int) (paths.Dirs, []Line) {
	t.Helper()
	d := paths.Dirs{State: t.TempDir()}
	for range k {
		if err := Append(d, started("builder-2")); err != nil {
			t.Fatal(err)
		}
	}
	got, bad, err := Read(d, "")
	if err != nil || bad != 0 || len(got) != k {
		t.Fatalf("Read = %d lines, %d bad, %v; want %d", len(got), bad, err, k)
	}
	return d, got
}

// rewrite puts line seq of d's log back as l.
func rewrite(t *testing.T, d paths.Dirs, seq int64, l Line) {
	t.Helper()
	p := filepath.Join(d.State, FileName)
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	ls := bytes.Split(bytes.TrimSuffix(b, []byte("\n")), []byte("\n"))
	nb, err := json.Marshal(l)
	if err != nil {
		t.Fatal(err)
	}
	ls[seq-1] = nb
	if err := os.WriteFile(p, append(bytes.Join(ls, []byte("\n")), '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
}

func seqs(ls []Line) []int64 {
	out := make([]int64, 0, len(ls))
	for _, l := range ls {
		out = append(out, l.Seq)
	}
	return out
}

func breakAt(t *testing.T, err error, seq int64) {
	t.Helper()
	var b *BreakError
	if !errors.As(err, &b) || b.Seq != seq {
		t.Fatalf("Since's error = %v, want a break at %d", err, seq)
	}
}

// TestSince holds the ledger's range: Since(10) serves 11 to 10+N with the
// head, and a line 12 that does not chain onto 11 is a break at 12.
func TestSince(t *testing.T) {
	t.Parallel()
	t.Run("serves the range and the head", func(t *testing.T) {
		t.Parallel()
		d, all := chainOf(t, 15)
		got, head, err := Since(d, 10, all[9].Hash, 3)
		if err != nil {
			t.Fatal(err)
		}
		if s := seqs(got); len(s) != 3 || s[0] != 11 || s[2] != 13 {
			t.Errorf("Since(10) served seqs %v, want 11 to 13", s)
		}
		if head.Seq != 15 || head.Hash != all[14].Hash {
			t.Errorf("head = seq %d, want 15 with its hash", head.Seq)
		}
	})
	t.Run("stops at the head", func(t *testing.T) {
		t.Parallel()
		d, all := chainOf(t, 15)
		got, _, err := Since(d, 10, all[9].Hash, 50)
		if err != nil || len(got) != 5 {
			t.Fatalf("Since(10, 50) = %v, %v; want 11 to 15", seqs(got), err)
		}
		got, head, err := Since(d, 15, all[14].Hash, 5)
		if err != nil || len(got) != 0 || head.Seq != 15 {
			t.Fatalf("Since(head) = %v, head %d, %v; want none and the head", seqs(got), head.Seq, err)
		}
	})
	t.Run("from genesis", func(t *testing.T) {
		t.Parallel()
		d, _ := chainOf(t, 3)
		got, _, err := Since(d, 0, Genesis, 10)
		if err != nil || len(got) != 3 {
			t.Fatalf("Since(0) = %v, %v; want 1 to 3", seqs(got), err)
		}
	})
	t.Run("a line 12 chained elsewhere is a break at 12", func(t *testing.T) {
		t.Parallel()
		d, all := chainOf(t, 15)
		forged, err := Seal(all[0].Hash, all[11]) // a seal of its own, onto another line
		if err != nil {
			t.Fatal(err)
		}
		rewrite(t, d, 12, forged)
		got, _, err := Since(d, 10, all[9].Hash, 3)
		breakAt(t, err, 12)
		if got != nil {
			t.Errorf("a break served %v", seqs(got))
		}
	})
	t.Run("a line 12 changed after its seal is a break at 12", func(t *testing.T) {
		t.Parallel()
		d, all := chainOf(t, 15)
		l := all[11]
		l.Reason = "changed after the seal"
		rewrite(t, d, 12, l)
		_, _, err := Since(d, 10, all[9].Hash, 3)
		breakAt(t, err, 12)
	})
	t.Run("a hash the caller holds that is not the line's is a break at the first", func(t *testing.T) {
		t.Parallel()
		d, all := chainOf(t, 15)
		_, _, err := Since(d, 10, all[8].Hash, 3)
		breakAt(t, err, 11)
	})
	t.Run("refuses a range it does not hold", func(t *testing.T) {
		t.Parallel()
		d, all := chainOf(t, 5)
		if _, _, err := Since(d, 6, all[4].Hash, 3); !errors.Is(err, ErrUnserved) {
			t.Errorf("Since past the head = %v, want ErrUnserved", err)
		}
		if _, _, err := Since(d, 1, all[0].Hash, 0); !errors.Is(err, ErrUnserved) {
			t.Errorf("Since of 0 lines = %v, want ErrUnserved", err)
		}
		if _, _, err := Since(paths.Dirs{State: t.TempDir()}, 1, Genesis, 3); !errors.Is(err, ErrUnserved) {
			t.Errorf("Since over no log = %v, want ErrUnserved", err)
		}
	})
	t.Run("a missing line is refused", func(t *testing.T) {
		t.Parallel()
		d, all := chainOf(t, 15)
		p := filepath.Join(d.State, FileName)
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		ls := bytes.SplitAfter(b, []byte("\n"))
		ls = append(ls[:11], ls[12:]...) // seq 12 gone
		if err := os.WriteFile(p, bytes.Join(ls, nil), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, _, err := Since(d, 10, all[9].Hash, 3); !errors.Is(err, ErrUnserved) {
			t.Errorf("Since over a gap = %v, want ErrUnserved", err)
		}
	})
}
