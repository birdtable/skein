package ledger

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// v2 is a schema 2 line with every field set, in Line's order.
const v2 = `{"schema":2,"at":"2026-11-02T22:30:00Z","project":"acme","agent":"builder-2","action":"started",` +
	`"reason":"declared and not running","by":"hub","config":"c1","exit":0,"session":"11111111-1111-4111-8111-111111111111",` +
	`"ticket":"acme/skein#12","minutes":3,"fresh":true,"past_limit":true,"account":"auto","machine":"box","seq":42,` +
	`"run_id":"r-1","class":"full","region":"eu","tenant":"acme-bank","payload_digest":"0a1b","prev_hash":"2c3d","hash":"4e5f"}`

// schema1 is every line of the fixture's runs.jsonl that is a schema 1
// line: what skein wrote before schema 2.
func schema1(t *testing.T) [][]byte {
	t.Helper()
	var out [][]byte
	for _, b := range bytes.Split(bytes.TrimSpace(fixture(t)), []byte("\n")) {
		if bytes.HasPrefix(b, []byte(`{"schema":1,`)) {
			out = append(out, b)
		}
	}
	if len(out) < 10 {
		t.Fatalf("the fixture holds %d schema 1 lines", len(out))
	}
	return out
}

// A schema 1 line from the old runs.jsonl decodes into the new Line with
// the chain fields empty, and is written back as it was, no key added; a
// schema 2 line round-trips with every field; Read and the feeder take
// both schemas and no other; a chain field not in lowercase hex is no
// line.
//
// What it costs when this fails: a machine upgraded to schema 2 forgets
// every action it took before, or a verifier hashes a line that is not the
// one written.
func TestLine(t *testing.T) {
	for _, b := range schema1(t) {
		var l Line
		if err := json.Unmarshal(b, &l); err != nil {
			t.Fatalf("%s: %v", b, err)
		}
		if l.Schema != 1 || l.Action == "" || l.At.IsZero() || l.Machine != "" || l.Seq != 0 || l.RunID != "" ||
			l.Class != "" || l.Region != "" || l.Tenant != "" || l.PayloadDigest != "" || l.PrevHash != "" || l.Hash != "" {
			t.Errorf("a schema 1 line read as %+v", l)
		}
		if back, err := json.Marshal(l); err != nil || !bytes.Equal(back, b) {
			t.Errorf("a schema 1 line written back:\n got %s\nwant %s (%v)", back, b, err)
		}
	}

	var l Line
	if err := json.Unmarshal([]byte(v2), &l); err != nil {
		t.Fatal(err)
	}
	if l.Machine != "box" || l.Seq != 42 || l.RunID != "r-1" || l.Class != ClassFull || l.Region != "eu" || l.Tenant != "acme-bank" ||
		l.PayloadDigest != "0a1b" || l.PrevHash != "2c3d" || l.Hash != "4e5f" || l.Exit == nil || *l.Exit != 0 || !l.Fresh || l.Minutes != 3 {
		t.Errorf("a schema 2 line read as %+v", l)
	}
	if back, err := json.Marshal(l); err != nil || string(back) != v2 {
		t.Errorf("a schema 2 line written back:\n got %s\nwant %s (%v)", back, v2, err)
	}
	// a line built, never read, is Line's fields in order
	l.keys = nil
	if back, err := json.Marshal(l); err != nil || string(back) != v2 {
		t.Errorf("a schema 2 line built:\n got %s\nwant %s (%v)", back, v2, err)
	}

	for _, bad := range []string{`"hash":"4E5F"`, `"prev_hash":"zz"`, `"payload_digest":"sha256:0a"`} {
		line := strings.Replace(`{"schema":2,"at":"2026-11-02T22:30:00Z","project":"acme","action":"started","reason":"r",X}`, "X", bad, 1)
		if err := json.Unmarshal([]byte(line), &Line{}); err == nil {
			t.Errorf("a line with %s was read", bad)
		}
	}

	for schema, want := range map[int]bool{0: false, 1: true, 2: true, 3: false} {
		if Readable(schema) != want {
			t.Errorf("Readable(%d) is %v", schema, !want)
		}
	}
	r := NewReader()
	r.Line([]byte(v2), 0)
	if f := r.Facts(); len(f.SkeinActions) != 1 || f.SkeinActions[0].Action != Started {
		t.Errorf("the feeder over a schema 2 line: %+v", f.SkeinActions)
	}
}

// Append writes schema 2, and Read takes it beside a schema 1 line, and
// skips a schema 3 one as no line it can read.
func TestLineReadTakesBothSchemas(t *testing.T) {
	d := paths.Dirs{State: t.TempDir()}
	p, err := Path(d)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	old := schema1(t)[0]
	three := `{"schema":3,"at":"2026-11-02T22:31:00Z","project":"acme","action":"started","reason":"r"}`
	if err := os.WriteFile(p, []byte(string(old)+"\n"+three+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Append(d, Line{Project: "acme", Agent: "hub", Action: Started, Reason: "declared", Machine: "box", Seq: 1,
		At: time.Date(2026, 11, 2, 22, 32, 0, 0, time.UTC)}); err != nil {
		t.Fatal(err)
	}
	lines, bad, err := Read(d, "acme")
	if err != nil || bad != 1 || len(lines) != 2 || lines[0].Schema != 1 || lines[1].Schema != Schema || lines[1].Machine != "box" {
		t.Fatalf("%v bad %d %+v", err, bad, lines)
	}
}

// A key Line has no field for, one a later skein adds, is kept and written
// back in the same place, its value as written; a field set since the
// read is written after the line's own keys, and one emptied is left out,
// so a verifier can hash the whole object.
//
// What it costs when this fails: a line an older skein rewrites loses
// what a newer one recorded, and the chain over it breaks.
func TestUnknownKeysSurvive(t *testing.T) {
	in := `{"schema":2,"at":"2026-11-02T22:30:00Z","later":{"a":[1,2],"b":"x"},"project":"acme","action":"started",` +
		`"reason":"r","approver":"ops","by":"hub","hash":"4e5f"}`
	var l Line
	if err := json.Unmarshal([]byte(in), &l); err != nil {
		t.Fatal(err)
	}
	if back, err := json.Marshal(l); err != nil || string(back) != in {
		t.Fatalf("a line with keys Line does not know, written back:\n got %s\nwant %s (%v)", back, in, err)
	}
	l.Reason, l.By, l.Machine = "changed", "", "box"
	want := `{"schema":2,"at":"2026-11-02T22:30:00Z","later":{"a":[1,2],"b":"x"},"project":"acme","action":"started",` +
		`"reason":"changed","approver":"ops","hash":"4e5f","machine":"box"}`
	if back, err := json.Marshal(l); err != nil || string(back) != want {
		t.Errorf("a line changed after its read:\n got %s\nwant %s (%v)", back, want, err)
	}
	// a Line copied keeps them, as the readers' slices of lines do
	lines := []Line{l}
	if back, err := json.Marshal(lines[0]); err != nil || !strings.Contains(string(back), `"later":{"a":[1,2],"b":"x"}`) {
		t.Errorf("a copied line lost its keys: %s (%v)", back, err)
	}
}
