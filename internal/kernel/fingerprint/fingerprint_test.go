package fingerprint

import (
	"errors"
	"io/fs"
	"slices"
	"sync"
	"testing"
	"time"
)

// files is a made-up filesystem's stats by path, which a test changes.
type files struct {
	mu sync.Mutex
	by map[string]info
}

type info struct {
	size int64
	mod  time.Time
	mode fs.FileMode
}

func (i info) Name() string       { return "" }
func (i info) Size() int64        { return i.size }
func (i info) Mode() fs.FileMode  { return i.mode }
func (i info) ModTime() time.Time { return i.mod }
func (i info) IsDir() bool        { return i.mode.IsDir() }
func (i info) Sys() any           { return nil }

func (f *files) stat(p string) (fs.FileInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	i, ok := f.by[p]
	if !ok {
		return nil, fs.ErrNotExist
	}
	return i, nil
}

func (f *files) set(p string, i info) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.by[p] = i
}

func (f *files) drop(p string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.by, p)
}

// A print has moved once any path it holds reads otherwise: a file's size,
// time or mode changed, a file gone, or one there where none was. A print
// from a file changed within Settle of its read has moved however it reads.
//
// What it costs when this fails: a fleet's config, or a clone's git fact,
// is kept past a person's edit, and the plan acts on settings no file holds.
func TestAPrintMovesWhenAnyPathItHoldsReadsOtherwise(t *testing.T) {
	t.Parallel()
	old := time.Now().Add(-time.Hour)
	fresh := func() *files {
		return &files{by: map[string]info{"a": {size: 1, mod: old}, "b": {size: 2, mod: old, mode: 0o600}}}
	}
	for _, c := range []struct {
		what   string
		change func(*files)
		moved  string
	}{
		{"nothing", func(*files) {}, ""},
		{"a's size", func(f *files) { f.set("a", info{size: 9, mod: old}) }, "a"},
		{"b's time", func(f *files) { f.set("b", info{size: 2, mod: old.Add(time.Second), mode: 0o600}) }, "b"},
		{"b's mode", func(f *files) { f.set("b", info{size: 2, mod: old, mode: 0o644}) }, "b"},
		{"a gone", func(f *files) { f.drop("a") }, "a"},
		{"c there", func(f *files) { f.set("c", info{mod: old}) }, "c"},
	} {
		f := fresh()
		p := Take(f.stat, time.Now(), []string{"a", "b", "c"})
		if !p.Settled() {
			t.Fatalf("%s: a print of hour-old files is not settled", c.what)
		}
		c.change(f)
		path, moved := p.Moved()
		if moved != (c.moved != "") || path != c.moved {
			t.Errorf("%s: Moved is %q %v, want %q", c.what, path, moved, c.moved)
		}
	}

	f := fresh()
	f.set("b", info{size: 2, mod: time.Now()})
	p := Take(f.stat, time.Now(), []string{"a", "b"})
	if p.Settled() {
		t.Error("a print of a file changed a moment ago is settled")
	}
	if path, moved := p.Moved(); !moved || path != "b" {
		t.Errorf("a young print's Moved is %q %v, want b", path, moved)
	}
	if _, moved := (Print{}).Moved(); !moved {
		t.Error("the zero print has not moved")
	}
}

// Kept reads a fact once and hands it back while its print stands, reads it
// again once the print moves, and keeps nothing read from a young print or
// from a read that failed; its counts say which Gets read.
//
// What it costs when this fails: a round reads every config file, or forks
// git, on every pass though nothing moved, the CPU the 14 Dec watch measured; or it
// keeps a fact past the change that should have dropped it.
func TestKeptReadsAgainOnlyWhenThePrintMoves(t *testing.T) {
	t.Parallel()
	old := time.Now().Add(-time.Hour)
	f := &files{by: map[string]info{"config": {size: 1, mod: old}}}
	var k Kept[string, int]
	reads := 0
	var fail error
	read := func(began time.Time) (int, Print, error) {
		reads++
		return reads, Take(f.stat, began, []string{"config"}), fail
	}
	get := func() int {
		t.Helper()
		v, err := k.Get("clone", read)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	// gets is n Gets' facts in turn.
	gets := func(n int) []int {
		t.Helper()
		out := make([]int, n)
		for i := range out {
			out[i] = get()
		}
		return out
	}
	if !slices.Equal(gets(3), []int{1, 1, 1}) {
		t.Fatalf("an unmoved fact was read again: %d reads", reads)
	}
	if hits, misses := k.Counts(); hits != 2 || misses != 1 {
		t.Errorf("counts %d hits %d misses, want 2 and 1", hits, misses)
	}

	f.set("config", info{size: 2, mod: old})
	if !slices.Equal(gets(2), []int{2, 2}) {
		t.Fatalf("a moved fact was not read again once: %d reads", reads)
	}

	f.set("config", info{size: 3, mod: time.Now()})
	if !slices.Equal(gets(2), []int{3, 4}) {
		t.Fatalf("a fact from a young print was kept: %d reads", reads)
	}

	f.set("config", info{size: 3, mod: old})
	fail = errors.New("unread")
	if _, err := k.Get("clone", read); err == nil {
		t.Fatal("a failed read's error was not handed back")
	}
	fail = nil
	if !slices.Equal(gets(2), []int{6, 6}) {
		t.Fatalf("a failed read was kept: %d reads", reads)
	}
	if hits, misses := k.Counts(); hits != 4 || misses != 6 {
		t.Errorf("counts %d hits %d misses, want 4 and 6", hits, misses)
	}
}
