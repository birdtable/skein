package spool

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

// A payload past a line's bound is kept whole as a blob: the line is under
// MaxLine with the blob's digest and size in place of its data, reads back
// through Parse, and the store's Get gives the payload's bytes, all
// 20,000 of them; a payload that fits stays on its line.
//
// What it costs when this fails: a long tool output or message is cut at
// 8 KiB and the rest is gone, or a line comes back that no reader parses.
func TestLargePayloadBecomesBlob(t *testing.T) {
	b, _ := blobs(t)
	body := strings.Repeat("0123456789", 2000)
	e := Event{V: Version, ID: "x", TS: time.Date(2026, 11, 4, 3, 0, 0, 0, time.UTC), Project: "acme", Kind: ToolAfter, Src: "hook",
		Data: map[string]any{"tool": "Bash", "output": body}}
	want, err := json.Marshal(e.Data)
	if err != nil {
		t.Fatal(err)
	}
	if len(want) < 20000 {
		t.Fatalf("the payload is %d bytes, want 20,000 or more", len(want))
	}
	got, err := Blobbed(e, b)
	if err != nil {
		t.Fatal(err)
	}
	line, err := Encode(got)
	if err != nil {
		t.Fatal(err)
	}
	if len(line) >= MaxLine || got.DataBlob != Digest(want) || got.DataBytes != len(want) || got.Data != nil {
		t.Errorf("the line is %d bytes, blob %q of %d bytes, data %v; want under %d, %s, %d, none",
			len(line), got.DataBlob, got.DataBytes, got.Data != nil, MaxLine, Digest(want), len(want))
	}
	back, err := Parse(bytes.TrimSuffix(line, []byte("\n")))
	if err != nil || back.DataBlob != got.DataBlob || back.DataBytes != got.DataBytes {
		t.Fatalf("the line does not read back: %+v, %v", back, err)
	}
	kept, err := b.Get(back.DataBlob)
	if err != nil || !bytes.Equal(kept, want) {
		t.Errorf("Get gave %d bytes, %v; want the payload's %d", len(kept), err, len(want))
	}
	d, err := DataOf(back, b)
	if err != nil || d["output"] != body || d["tool"] != "Bash" {
		t.Errorf("DataOf: %v, the output %d bytes", err, len(d["output"].(string)))
	}
	small := Event{V: Version, TS: e.TS, Project: "acme", Kind: ToolAfter, Src: "hook", Data: map[string]any{"tool": "Bash"}}
	if s, err := Blobbed(small, b); err != nil || s.DataBlob != "" || s.Data["tool"] != "Bash" {
		t.Errorf("a payload that fits a line became %+v, %v", s, err)
	}
}

// A line's blob keys are refused when they cannot be true: a size below
// one byte or past MaxBlob, a size with no digest, a digest that is no
// sha256, data beside a blob; and a blob of another size than its line
// says is refused as it is read.
//
// What it costs when this fails: a crafted line points a reader at a
// path outside the store, or claims a blob it never had, and the index
// counts bytes that were never written.
func TestABlobLineThatCannotBeTrueIsRefused(t *testing.T) {
	digest := strings.Repeat("ab", 32)
	head := `{"v":1,"id":"x","ts":"2026-11-04T03:00:00Z","project":"acme","kind":"tool.after","src":"hook",`
	for name, rest := range map[string]string{
		"a negative size":         `"data_blob":"` + digest + `","data_bytes":-5}`,
		"no size":                 `"data_blob":"` + digest + `"}`,
		"a size past a blob":      `"data_blob":"` + digest + `","data_bytes":99999999999}`,
		"a size, no digest":       `"data_bytes":20000}`,
		"a digest that is a path": `"data_blob":"../../../../etc/passwd","data_bytes":20000}`,
		"data beside a blob":      `"data":{"tool":"Bash"},"data_blob":"` + digest + `","data_bytes":20000}`,
	} {
		if e, err := Parse([]byte(head + rest)); err == nil {
			t.Errorf("%s was read: %+v", name, e)
		}
	}
	b, dir := blobs(t)
	d, err := b.Put([]byte(`{"tool":"Bash"}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := DataOf(Event{DataBlob: d, DataBytes: 20000}, b); !errors.Is(err, ErrBlobSize) {
		t.Errorf("a line that lies about its blob's size: %v, want ErrBlobSize", err)
	}
	if _, err := DataOf(Event{DataBlob: strings.Repeat("cd", 32), DataBytes: 3}, b); !errors.Is(err, ErrNoBlob) {
		t.Errorf("a blob that is not kept: %v, want ErrNoBlob", err)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Errorf("the store's folder: %v", err)
	}
}
