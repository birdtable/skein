package plan

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/facts/ledger"
)

// The watch's look at the ledger's tail takes whole lines,
// leaves a torn last one for the next look, and passes over one past
// ledger.MaxLine instead of waiting on it for good.
//
// What it costs when this fails: a line half written is acted on, or one
// long line stops the watch from seeing any line after it.
func TestNewLinesTakesWholeLinesAndPassesOverALongOne(t *testing.T) {
	t.Parallel()
	p := filepath.Join(t.TempDir(), "runs.jsonl")
	body := "a\n" + strings.Repeat("x", ledger.MaxLine+1) + "\nb\n\nc"
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	got, n := newLines(p, 0, int64(len(body)))
	if len(got) != 2 || string(got[0]) != "a" || string(got[1]) != "b" || n != int64(len(body)-1) {
		t.Errorf("%q, %d bytes", got, n)
	}
	if got, n := newLines(p, n, int64(len(body))); len(got) != 0 || n != 0 {
		t.Errorf("a torn last line: %q, %d bytes", got, n)
	}
}
