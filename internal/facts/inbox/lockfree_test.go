package inbox

import (
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// Held reads with no lock and counts only whole lines, so a note
// another process is writing, its last line not yet ended, is not counted,
// and TakeTo cannot mark it taken before it is whole. The next post ends
// the torn line first, as a line of its own.
//
// What it costs when this fails: a hook marks a half-written note taken,
// and the agent never reads it.
func TestATornLastLineIsNotCounted(t *testing.T) {
	d := paths.Dirs{State: t.TempDir()}
	at := time.Date(2026, 12, 3, 16, 0, 0, 0, time.UTC)
	if err := Post(d, "acme", "hub", Note{ID: "n1", At: at, From: "builder-2", Text: "one"}); err != nil {
		t.Fatal(err)
	}
	p, _ := Path(d, "acme", "hub")
	f, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(`{"id":"n2","from":"builder-2","text":"half`); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	notes, mark, err := Held(d, "acme", "hub")
	if err != nil || len(notes) != 1 || notes[0].ID != "n1" || mark != 1 {
		t.Fatalf("held with a torn last line: %+v %d %v, want n1 and mark 1", notes, mark, err)
	}
	if err := TakeTo(d, "acme", "hub", mark); err != nil {
		t.Fatal(err)
	}
	if err := Post(d, "acme", "hub", Note{ID: "n3", At: at, From: "builder-2", Text: "three"}); err != nil {
		t.Fatal(err)
	}
	notes, mark, err = Held(d, "acme", "hub")
	if err != nil || len(notes) != 1 || notes[0].ID != "n3" || mark != 3 {
		t.Errorf("held after the next post: %+v %d %v, want n3 and mark 3", notes, mark, err)
	}
}

// TakeTo and Handed at once, each with its own mark, leave the
// highest: the marks' own lock keeps a lower write from landing last.
//
// What it costs when this fails: a mark goes back, and notes the agent read
// are delivered again.
func TestMarksAtOnceNeverMoveBack(t *testing.T) {
	d := paths.Dirs{State: t.TempDir()}
	if err := Post(d, "acme", "hub", Note{ID: "n1", From: "skein", Text: "one"}); err != nil {
		t.Fatal(err)
	}
	const top = 40
	var wg sync.WaitGroup
	for i := 1; i <= top; i++ {
		wg.Go(func() {
			if err := TakeTo(d, "acme", "hub", i); err != nil {
				t.Error(err)
			}
		})
		wg.Go(func() {
			if err := Handed(d, "acme", "hub", i); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	p, _ := Path(d, "acme", "hub")
	if taken, handed := readMark(p+".taken"), readMark(p+handedSuffix); taken != top || handed != top {
		t.Errorf("the marks after %d moves at once: taken %d, handed %d", top, taken, handed)
	}
}

// Eight kicks at once write one: each reads the last line and
// appends under Append's own hold.
//
// What it costs when this fails: the inbox grows by a kick per caller.
func TestKicksAtOnceWriteOne(t *testing.T) {
	d := paths.Dirs{State: t.TempDir()}
	at := time.Date(2026, 12, 3, 16, 0, 0, 0, time.UTC)
	if err := Post(d, "acme", "designer", Note{ID: "n1", At: at, From: "hub", Text: "62 is yours"}); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if err := Kick(d, "acme", "designer", at); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	p, _ := Path(d, "acme", "designer")
	if raw, _ := os.ReadFile(p); strings.Count(string(raw), `{"kick"`) != 1 {
		t.Errorf("eight kicks at once:\n%s", raw)
	}
}
