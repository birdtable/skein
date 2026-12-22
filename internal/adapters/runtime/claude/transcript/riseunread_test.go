package transcript

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// Replies that did not read find no warning, and that is not a context read
// and under its warning.
//
// What it costs when this fails: a climb is taken for ended, and its agent
// and lead are told of it again.
func TestARiseOfRepliesThatDidNotReadIsUnread(t *testing.T) {
	t.Parallel()
	q := spec.ContextAsk{Window: time.Hour, Limit: 300000, Share: 80}
	gone := filepath.Join(isolate.TempDir(t), "gone.jsonl")
	r := riseIn([]string{gone}, q, time.Now(), nil)
	if r == nil || !r.Unread || !r.PastSince().IsZero() {
		t.Errorf("replies that did not read: %+v, want an unread rise with no warning", r)
	}
}
