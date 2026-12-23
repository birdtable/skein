package daylog

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The fleet worker's log writer is a timberjack logger that starts a new
// file at local midnight and keeps seven files: it "rotates
// per day and keeps 7". Nine old days lie beside the log; one more rotation
// leaves the log and six old files, the newest, and the oldest go. Keeping
// one more (MaxBackups at Kept), or none of the old days removed, leaves
// eight or eleven, and the count is red.
//
// What it costs when this fails: the fleet worker's log grows without end, or the
// days a person reads after a night's trouble are gone.
func TestTheWatchLogStartsAFileADayAndKeepsSeven(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "watch.log")
	l := Logger(path, Kept)
	t.Cleanup(func() { _ = l.Close() })
	if l.Filename != path || !slices.Equal(l.RotateAt, []string{"00:00"}) || !l.LocalTime {
		t.Fatalf("the day log: file %q, rotate at %v, local time %v; want %q, [00:00], true", l.Filename, l.RotateAt, l.LocalTime, path)
	}
	old := make([]string, 0, 9)
	for d := 1; d <= 9; d++ {
		name := filepath.Join(dir, "watch-"+time.Date(2026, 11, d, 0, 0, 0, 0, time.Local).Format("2006-01-02T15-04-05.000")+"-time.log")
		if err := os.WriteFile(name, []byte("a day\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		old = append(old, name)
	}
	if _, err := l.Write([]byte("today\n")); err != nil {
		t.Fatal(err)
	}
	if err := l.Rotate(); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Write([]byte("after midnight\n")); err != nil {
		t.Fatal(err)
	}
	// the old files go in timberjack's own goroutine, which Close waits for
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(dir, "*"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != Kept {
		t.Fatalf("%d files kept, want %d: %v", len(files), Kept, files)
	}
	for _, gone := range old[:4] {
		if slices.Contains(files, gone) {
			t.Errorf("%s, among the oldest, was kept", filepath.Base(gone))
		}
	}
	for _, kept := range append(old[4:], path) {
		if !slices.Contains(files, kept) {
			t.Errorf("%s, among the newest, went", filepath.Base(kept))
		}
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "after midnight\n" {
		t.Errorf("today's file holds %q (%v), want the line written after the rotation", b, err)
	}
}

// What the process prints on os.Stdout and os.Stderr, as the watch's
// session does, goes to the day log until the streams are put back, and
// then the streams are the process's own again; "" leaves them as they
// are. It is not parallel: it takes the process's streams.
//
// What it costs when this fails: the watch's lines stay on the login
// service's redirect and never rotate, or the streams stay on a closed pipe,
// or a line carries no time to date it by.
func TestStreamsSendsTheProcesssLinesToTheDayLogAndPutsThemBack(t *testing.T) { //nolint:paralleltest // serial: it takes the process's streams
	out, errOut := os.Stdout, os.Stderr //nolint:forbidigo // the process's streams, which Streams takes and puts back
	StreamsKeeping("", Kept)()
	if os.Stdout != out || os.Stderr != errOut { //nolint:forbidigo // as above
		t.Fatal("StreamsKeeping(\"\") moved the streams")
	}
	path := filepath.Join(t.TempDir(), "state", "watch.log")
	restore := StreamsKeeping(path, Kept)
	_, _ = os.Stdout.WriteString("a round\n")   //nolint:forbidigo // as the watch's session prints
	_, _ = os.Stderr.WriteString("a warning\n") //nolint:forbidigo // as above
	restore()
	if os.Stdout != out || os.Stderr != errOut { //nolint:forbidigo // as above
		t.Error("the streams were not put back")
	}
	b, err := os.ReadFile(path)
	lines := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	if err != nil || len(lines) != 2 {
		t.Fatalf("the day log holds %q (%v), want both lines", b, err)
	}
	for i, want := range []string{"a round", "a warning"} {
		stamp, text, _ := strings.Cut(lines[i], " ")
		if _, perr := time.Parse("2006-01-02T15:04:05Z", stamp); perr != nil || text != want {
			t.Errorf("line %d is %q, want its UTC time and %q", i, lines[i], want)
		}
	}
}

// refusing is a log that takes nothing.
type refusing struct{}

func (refusing) Write([]byte) (int, error) { return 0, os.ErrPermission }

// A chunk the day log refuses goes to the fallback, and the pipe is
// read to its end all the same, so no writer waits on a full pipe.
//
// What it costs when this fails: a full disk stops the watch mid-line.
func TestDrainSendsWhatTheLogRefusesToTheFallback(t *testing.T) {
	t.Parallel()
	var fallback strings.Builder
	drain(strings.NewReader("a line\n"), refusing{}, &fallback)
	if fallback.String() != "a line\n" {
		t.Errorf("the fallback holds %q", fallback.String())
	}
}

// A day log that keeps keep files, as the Engine's does with
// [engine] log_keep, holds one file a day across the midnights it is
// written through, and past the count the oldest day goes. A Logger that
// ignored keep, as one at seven, keeps every day here.
//
// What it costs when this fails: the Engine's log grows without end, or a
// person's log_keep is not what is kept.
func TestADayLogKeepsItsCountOfDaysAndTheOldestGoes(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	l := Logger(filepath.Join(dir, "engine.log"), 3)
	t.Cleanup(func() { _ = l.Close() })
	// timberjack tells days apart by the time in a file's name, so the
	// days before today are files named for them, as its rotations name them
	for d := 1; d <= 3; d++ {
		name := filepath.Join(dir, "engine-"+time.Date(2026, 11, d, 0, 0, 0, 0, time.Local).Format("2006-01-02T15-04-05.000")+"-time.log")
		if err := os.WriteFile(name, []byte(fmt.Sprintf("day %d\n", d)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := l.Write([]byte("day 4\n")); err != nil {
		t.Fatal(err)
	}
	if err := l.Rotate(); err != nil { // midnight
		t.Fatal(err)
	}
	if _, err := l.Write([]byte("day 5\n")); err != nil {
		t.Fatal(err)
	}
	if err := l.Close(); err != nil { // waits for the old files' removal
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(dir, "*"))
	if err != nil {
		t.Fatal(err)
	}
	held := make([]string, 0, len(files))
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		held = append(held, string(b))
	}
	slices.Sort(held)
	if want := []string{"day 3\n", "day 4\n", "day 5\n"}; !slices.Equal(held, want) {
		t.Errorf("the files hold %q, want one a day, the newest three: %q", held, want)
	}
}
