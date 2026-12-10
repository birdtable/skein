package capture

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/derived"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec/factfake"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A pass says how much of the history its record holds: of the files it
// listed, how many and how many bytes are taken in, and how many wait for
// a put and how long the oldest has. A backlog over the bound shows part
// taken, then all of it, and what is kept for status reads back the same.
//
// What it costs when this fails: a machine taking in a long history shows
// nothing of it, and a person reads a busy Engine as a stuck one.
func TestAPassSaysHowMuchOfTheHistoryIsTakenIn(t *testing.T) {
	t.Parallel()
	dir, rows := isolate.TempDir(t), &factfake.FactRows{}
	var size int64
	for i := range 6 {
		p := session(t, dir, fmt.Sprintf("s%d", i), 1_000)
		at := time.Now().Add(-time.Duration(i) * time.Hour)
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
		st, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		size += st.Size()
	}
	f := feed(t, rows, 4*time.Second, time.Second)
	if p := f.Progress(); !p.At.IsZero() || p.Of != 0 {
		t.Errorf("before a pass the progress is %+v, want none", p)
	}
	agents := []Agent{{Name: "builder", Folders: []string{dir}}}
	f.Round(t.Context(), agents)
	first := f.Progress()
	if first.Of != 6 || first.Taken == 0 || first.Taken >= 6 || first.OfBytes != size || first.TakenBytes >= size || first.At.IsZero() {
		t.Errorf("after the first pass of a backlog the progress is %+v, want part of 6 files and %d bytes", first, size)
	}
	f.o.Cache = isolate.TempDir(t)
	for range 6 {
		f.Round(t.Context(), agents)
	}
	all := f.Progress()
	if all.Taken != 6 || all.TakenBytes != size || all.Waiting != 0 || all.Longest != 0 {
		t.Errorf("after the backlog the progress is %+v, want all 6 files and %d bytes, none waiting", all, size)
	}
	var got Progress
	if err := derived.Read(paths.Dirs{Cache: f.o.Cache}, f.o.Project, ProgressName, &got); err != nil || got != all {
		t.Errorf("the pass kept %+v (%v) in skein's cache, want %+v", got, err, all)
	}
}
