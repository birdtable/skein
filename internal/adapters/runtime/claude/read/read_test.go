package read

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// FuzzParse: whatever a record file holds, mid-write or hostile, the
// reader returns a reading or an error, never panics, and never takes the
// list's keys from a file (a record holds none of them).
func FuzzParse(f *testing.F) {
	f.Add([]byte(`{"pid":4101,"procStart":"Tue Oct 20 09:00:00 2026","sessionId":"s","cwd":"/x","status":"busy","startedAt":1,"statusUpdatedAt":2}`))
	f.Add([]byte(`{"pid":4101,"cwd":"/x","status":"busy","state":"failed","waitingFor":"x"}`))
	f.Add([]byte(`{"pid":-1}`))
	f.Add([]byte(`{"pid":1e99,"cwd":`))
	f.Add([]byte(`{"pid":4101,"cwd":"/x","status":"busy"}}],"waitingFor":"permission prompt"}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		rd := Parse(b)
		if rd.Source != spec.SourceRecord {
			t.Fatalf("source %q", rd.Source)
		}
		if rd.Err == nil && (rd.Record.PID <= 0 || rd.Record.Cwd == "") {
			t.Fatalf("a record with no pid or folder read clean: %+v", rd.Record)
		}
		if rd.Record.BgState != "" || rd.Record.WaitingFor != "" {
			t.Fatalf("a record file gave the list's keys: %+v", rd.Record)
		}
		_ = state.Derive(state.Facts{Record: &rd, Alive: spec.Yes})
	})
}

// A record file bigger than any Claude writes is refused, not read whole
// into memory; it stays in the list as unread, so its session is unknown.
func TestAnOversizedRecordIsUnread(t *testing.T) {
	d := t.TempDir()
	if err := os.WriteFile(filepath.Join(d, "4101.json"), []byte(`{"pid":4101,"cwd":"/x","name":"`+strings.Repeat("a", MaxRecord)+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	reads, err := Records(d)
	if err != nil || len(reads) != 1 || reads[0].Err == nil || reads[0].PID() != 4101 {
		t.Errorf("%+v %v", reads, err)
	}
}

// The reader opens <pid>.json and nothing else, keeps a file it could not
// parse as unknown rather than dropping it, and reads a missing folder as no
// sessions.
func TestRecordsAreReadAndUnreadableOnesKept(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("101.json", `{"pid":101,"cwd":"/w/builder","sessionId":"s1","status":"busy","statusUpdatedAt":1760950000000,"procStart":"x"}`)
	write("102.json", `{"pid":102,"cwd":"/w/hub",`)
	write("103.json", `{"status":"idle"}`)
	write("101.abc.key", `not for us`)
	write("notes.json", `{}`)

	reads, err := Records(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(reads) != 3 {
		t.Fatalf("read %d files, want the three <pid>.json: %+v", len(reads), reads)
	}
	if reads[0].Err != nil || reads[0].Record.Status != spec.StatusBusy || reads[0].Record.Since().IsZero() {
		t.Errorf("101: %+v", reads[0])
	}
	if reads[1].Err == nil || reads[2].Err == nil {
		t.Errorf("102 and 103 should be kept as unreadable: %+v %+v", reads[1], reads[2])
	}
	if reads[1].PID() != 102 || reads[0].PID() != 101 {
		t.Errorf("an unreadable record keeps the pid its file is named for: %d", reads[1].PID())
	}

	none, err := Records(filepath.Join(dir, "missing"))
	if err != nil || none != nil {
		t.Errorf("a missing folder: %v %v", none, err)
	}
}

// A sessions folder that is a file, or lies below one, was not read, on
// every system, and its error is not that nothing is there. One that is
// missing, its home too, is no sessions.
//
// What it costs when this fails: on Windows an agent whose sessions can't be
// read is called stopped, and a second one starts beside it (R5).
func TestAFileWhereTheSessionsFolderGoesIsUnread(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, []byte("not a folder"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, at := range []string{file, filepath.Join(file, "sessions"), filepath.Join(file, "home", "sessions")} {
		if reads, err := Records(at); err == nil || errors.Is(err, fs.ErrNotExist) || reads != nil {
			t.Errorf("%s: %v %v, want it unread", at, reads, err)
		}
	}
	for _, at := range []string{filepath.Join(dir, "missing"), filepath.Join(dir, "missing", "sessions")} {
		if reads, err := Records(at); err != nil || reads != nil {
			t.Errorf("%s: %v %v, want no sessions", at, reads, err)
		}
	}
}
