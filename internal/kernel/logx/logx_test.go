package logx

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

// A log line never holds what a session said or a token: a key that holds
// one is dropped whatever it holds, a secret in any other string is
// redacted, and a long value is cut.
//
// What it costs when this fails: a panic's log line carries a message a
// person sent an agent, or a key pasted into it, into a file on disk.
func TestALogLineHoldsNoMessageAndNoToken(t *testing.T) {
	var b bytes.Buffer
	l := New(&b)
	key := "sk-ant-api03-" + strings.Repeat("k", 95)
	l.Error("the view failed", "path", "/api/p/acme/snapshot", "message", "please deploy to prod", "Authorization", "Bearer x",
		"err", errors.New("read "+key), "prompt_text", "hi", "long", strings.Repeat("x", 2000))
	got := b.String()
	for _, leak := range []string{"please deploy", "Bearer", strings.Repeat("k", 30), `"hi"`} {
		if strings.Contains(got, leak) {
			t.Errorf("the line holds %q: %s", leak, got)
		}
	}
	if !strings.Contains(got, `"path":"/api/p/acme/snapshot"`) || !strings.Contains(got, "[redacted: anthropic-api-key]") || strings.Count(got, "x") > MaxValue+10 {
		t.Errorf("%s", got)
	}
	Discard().Error("nothing")
}
