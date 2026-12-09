package transcript

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A read back for the context's rise hands each main-thread reply's
// context, newest first, and stops at the reply stop names, keeping it: a
// sidechain's reply, a user line and a last line still being written are
// none of the session's replies.
//
// What it costs when this fails: status's rise and the context warning
// read a subagent's context as the session's, or read the whole file back.
func TestARiseReadsTheRepliesNewestFirstAndStopsWhereAsked(t *testing.T) {
	t.Parallel()
	reply := func(at string, in int) string {
		return `{"type":"assistant","timestamp":"` + at + `","message":{"id":"` + at + `","model":"claude-opus-5-5","role":"assistant","usage":{"input_tokens":` + strconv.Itoa(in) + `}}}` + "\n"
	}
	body := reply("2026-12-08T10:00:00Z", 1000) +
		`{"type":"user","timestamp":"2026-12-08T10:01:00Z","message":{"role":"user","content":"go"}}` + "\n" +
		reply("2026-12-08T10:02:00Z", 2000) +
		`{"type":"assistant","timestamp":"2026-12-08T10:03:00Z","isSidechain":true,"message":{"id":"side","model":"claude-opus-5-5","role":"assistant","usage":{"input_tokens":99999}}}` + "\n" +
		reply("2026-12-08T10:04:00Z", 3000) +
		`{"type":"assistant","timestamp":"2026-12-08T10:05:00Z","message":{"id":"m","model":"claude-opus-5-5","role":"assistant","usage":{"input_tokens":9`
	path := filepath.Join(isolate.TempDir(t), "s.jsonl")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	all, err := ReadReplies(path, func(spec.TranscriptReading) bool { return false })
	if err != nil || len(all) != 3 || all[0].Context != 3000 || all[1].Context != 2000 || all[2].Context != 1000 ||
		!all[0].At.Equal(time.Date(2026, 12, 8, 10, 4, 0, 0, time.UTC)) {
		t.Fatalf("read %+v, %v; want 3000, 2000 and 1000, newest first", all, err)
	}
	some, err := ReadReplies(path, func(r spec.TranscriptReading) bool { return r.Context <= 2000 })
	if err != nil || len(some) != 2 || some[1].Context != 2000 {
		t.Errorf("read %+v, %v; want it to stop at, and keep, the 2000 reply", some, err)
	}
}
