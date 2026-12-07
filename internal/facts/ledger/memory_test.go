package ledger

import (
	"testing"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// kept is the Memory book this test binary wired.
func kept(t *testing.T) *Memory {
	t.Helper()
	b, err := book()
	if err != nil {
		t.Fatal(err)
	}
	m, ok := b.(*Memory)
	if !ok {
		t.Fatalf("the wired book is %T, not the Memory book", b)
	}
	return m
}

// held is the text the wired book holds for d's state folder, a line each.
func held(t *testing.T, d paths.Dirs) []byte {
	t.Helper()
	return kept(t).held(d)
}

// plant sets the text the wired book holds for d's state folder, as a
// chain an older skein, or a broken one, left.
func plant(t *testing.T, d paths.Dirs, text []byte) {
	t.Helper()
	kept(t).Edit(d, func([]byte) []byte { return text })
}
