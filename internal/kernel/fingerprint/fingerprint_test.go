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

// A print as it was seen drops its young path and moves only once a stat
// reads otherwise, while the print itself has still moved at that path.
//
// What it costs when this fails: a watch on a fleet's config runs a round
// on every print it is handed for a file written just before its read, back
// to back, and the rounds a real move starts are lost among them.
func TestAPrintAsSeenMovesOnlyOnAStat(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 15, 22, 0, 0, 0, time.UTC)
	f := &files{by: map[string]info{"skein.toml": {size: 1, mod: now}}}
	p := Take(f.stat, now, []string{"skein.toml"})
	if path, moved := p.Moved(); !moved || path != "skein.toml" {
		t.Fatalf("the young print: Moved = %q, %v", path, moved)
	}
	seen := p.Seen()
	if !seen.Settled() {
		t.Error("the print as seen is not settled")
	}
	if path, moved := seen.Moved(); moved {
		t.Fatalf("the print as seen moved at %q with no stat changed", path)
	}
	f.set("skein.toml", info{size: 2, mod: now})
	if path, moved := seen.Moved(); !moved || path != "skein.toml" {
		t.Errorf("after a write: Moved = %q, %v", path, moved)
	}
}

// A saved print read back stands while its paths do and moves when one
// does, one that was not there included; a young print is not saved, and a
// file that holds no path is refused.
//
// What it costs when this fails: a command trusts a fact another process
// kept after the files it rests on moved, for ever where it rests on none.
func TestASavedPrintMovesAsTheOneItWasSavedFrom(t *testing.T) {
	t.Parallel()
	old := time.Now().Add(-time.Hour)
	f := &files{by: map[string]info{"config": {size: 1, mod: old, mode: 0o600}}}
	b, err := Take(f.stat, time.Now(), []string{"config", "packed-refs"}).Save()
	if err != nil {
		t.Fatal(err)
	}
	p, err := Saved(f.stat, b)
	if err != nil {
		t.Fatal(err)
	}
	if path, moved := p.Moved(); moved {
		t.Fatalf("read back, it moved at %q with nothing changed", path)
	}
	f.set("packed-refs", info{size: 1, mod: old})
	if path, moved := p.Moved(); !moved || path != "packed-refs" {
		t.Errorf("a file that appeared: Moved = %q, %v", path, moved)
	}
	f.set("config", info{size: 1, mod: time.Now()})
	if _, err := Take(f.stat, time.Now(), []string{"config"}).Save(); err == nil {
		t.Error("a young print was saved")
	}
	for _, bad := range []string{"", "[]", "null", "{"} {
		if _, err := Saved(f.stat, []byte(bad)); err == nil {
			t.Errorf("%q was read as a print", bad)
		}
	}
}

// A print says what changed at a time or after it, and within Settle before
// it, and nothing of what is older.
//
// What it costs when this fails: a roster edited while the Engine was down is
// not read as it starts, and an agent added there waits for the safety round.
func TestAPrintSaysWhatChangedSinceATime(t *testing.T) {
	t.Parallel()
	at := time.Now().Add(-time.Hour)
	f := &files{by: map[string]info{"old": {mod: at.Add(-time.Minute)}, "near": {mod: at.Add(-Settle)}}}
	if path, moved := Take(f.stat, time.Now(), []string{"old", "gone"}).After(at); moved {
		t.Errorf("%q moved, want nothing", path)
	}
	if path, moved := Take(f.stat, time.Now(), []string{"old", "near"}).After(at); !moved || path != "near" {
		t.Errorf("%q, %v; want near moved", path, moved)
	}
}

// A print from a Look is not settled where a path it looked at reads
// otherwise after the read: removed, made or rewritten.
//
// What it costs when this fails: a file removed while it is read leaves its
// old fact kept for as long as it stays away.
func TestALooksPrintIsNotSettledWhereAPathMovedDuringTheRead(t *testing.T) {
	t.Parallel()
	old := time.Now().Add(-time.Hour)
	for _, c := range []struct {
		what   string
		during func(*files)
		young  string
	}{
		{"nothing", func(*files) {}, ""},
		{"a removed", func(f *files) { f.drop("a") }, "a"},
		{"b made", func(f *files) { f.set("b", info{mod: old}) }, "b"},
		{"a rewritten", func(f *files) { f.set("a", info{size: 9, mod: old}) }, "a"},
	} {
		f := &files{by: map[string]info{"a": {size: 1, mod: old}}}
		l := Begin(f.stat, time.Now(), []string{"a", "b"})
		c.during(f)
		for what, p := range map[string]Print{"its own paths": l.Take(nil), "more paths": l.Take([]string{"c", "a", "b"})} {
			if path, moved := p.Moved(); path != c.young || moved != (c.young != "") || p.Settled() == moved {
				t.Errorf("%s, %s: Moved is %q %v, want %q", c.what, what, path, moved, c.young)
			}
		}
	}
}
