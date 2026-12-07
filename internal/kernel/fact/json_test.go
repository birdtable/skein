package fact

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"reflect"
	"testing"
)

// A FileID read back from its JSON is the same file, head and all: it
// matches a longer head of the same start and not another file's, and a
// digest that is not 32 bytes is refused.
//
// What it costs when this fails: a file resumed through the engine's socket
// matches nothing, and every transcript is read again from its start.
func TestAFileIDCrossesJSONWithItsHead(t *testing.T) {
	t.Parallel()
	id := Named(SourceTranscript, "/home/acme/.claude/projects/a/s.jsonl", 600, bytes.Repeat([]byte("{}\n"), 200))
	id.Machine, id.Dev = "box", 7
	b, err := json.Marshal(id)
	if err != nil {
		t.Fatal(err)
	}
	var back FileID
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(back, id) {
		t.Fatalf("read back as %+v, want %+v", back, id)
	}
	short := sha(id.head[:300])
	if !back.Matches(300, short) || back.Matches(300, sha([]byte("other"))) {
		t.Error("the file read back does not match its own start, or matches another's")
	}
	if err := json.Unmarshal([]byte(`{"machine":"box","ino":1,"head_sum":"AAEC"}`), &back); err == nil {
		t.Error("a digest of 3 bytes is taken")
	}
}

func sha(b []byte) []byte { s := sha256.Sum256(b); return s[:] }
