package ledger

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// removedText is the made-up content a tombstone records as erased.
const removedText = `a prompt the operator asked to erase: "builder-2, ask box for the acme key"`

// tombstone is a digest-keeping erasure of removed from run r-1's prompt.
func tombstone() Tombstone {
	return Tombstone{Project: "acme", EntityKind: "run", EntityID: "r-1", Field: "prompt", Why: "erasure-request", By: "operator",
		Kept: KeptDigest, Removed: []byte(removedText), At: time.Date(2026, 11, 2, 9, 30, 0, 0, time.UTC)}
}

// threeLines is a log in a folder of the test's own: a start, a
// tombstone, and a start after it.
func threeLines(t *testing.T) []byte {
	t.Helper()
	d := appendDirs(t)
	if err := Append(d, started("hub")); err != nil {
		t.Fatal(err)
	}
	if err := AppendTombstone(d, tombstone()); err != nil {
		t.Fatal(err)
	}
	if err := Append(d, started("builder-2")); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(d.State, FileName))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// A tombstone line appends onto the chain, Verify holds the log, and the
// content it records as removed is nowhere in the file, as written or as
// JSON spells it: only its digest is. A pointer is kept as itself, nothing
// as nothing, and a tombstone that would carry its content, lacks a field
// or keeps what the list does not name is refused.
//
// What it costs when this fails: an erasure leaves the erased bytes in the
// ledger, or breaks the chain every later line hangs on.
func TestTombstoneLine(t *testing.T) {
	t.Parallel()
	b := threeLines(t)
	removed := []byte(removedText)
	rep, err := Verify(bytes.NewReader(b))
	if err != nil || rep.First != nil || rep.Lines != 3 {
		t.Fatalf("the log with a tombstone: %+v, first %+v, %v", rep, rep.First, err)
	}
	quoted, _ := json.Marshal(removedText)
	if bytes.Contains(b, removed) || bytes.Contains(b, quoted[1:len(quoted)-1]) {
		t.Errorf("the removed content is in the file:\n%s", b)
	}
	var line map[string]any
	if err := json.Unmarshal(bytes.Split(b, []byte("\n"))[1], &line); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(removed)
	for k, want := range map[string]any{"action": Tombstoned, "entity_kind": "run", "entity_id": "r-1", "field": "prompt", "why": "erasure-request",
		"by": "operator", "kept": "digest", "removed_digest": hex.EncodeToString(sum[:]), "seq": 2.0} {
		if line[k] != want {
			t.Errorf("the tombstone's %s = %v, want %v", k, line[k], want)
		}
	}

	p := tombstone()
	p.Kept, p.Pointer = KeptPointer, "acme-store://runs/r-1/prompt"
	if l, err := p.Line(); err != nil || !strings.Contains(mustJSON(t, l), `"pointer":"acme-store://runs/r-1/prompt"`) || strings.Contains(mustJSON(t, l), "removed_digest") {
		t.Errorf("a pointer tombstone: %s, %v", mustJSON(t, l), err)
	}
	n := tombstone()
	n.Kept = KeptNothing
	if l, err := n.Line(); err != nil || strings.Contains(mustJSON(t, l), "removed_digest") || strings.Contains(mustJSON(t, l), "pointer") {
		t.Errorf("a tombstone that keeps nothing: %s, %v", mustJSON(t, l), err)
	}
	for name, change := range map[string]func(*Tombstone){
		"its content in its why":     func(t *Tombstone) { t.Why = "erasure of " + removedText },
		"its content in its id":      func(t *Tombstone) { t.EntityID = removedText },
		"no field":                   func(t *Tombstone) { t.Field = "" },
		"no by":                      func(t *Tombstone) { t.By = "" },
		"keeps all of it":            func(t *Tombstone) { t.Kept = "full" },
		"a pointer it does not keep": func(t *Tombstone) { t.Pointer = "acme-store://x" },
	} {
		bad := tombstone()
		change(&bad)
		d := appendDirs(t)
		if err := AppendTombstone(d, bad); err == nil {
			t.Errorf("a tombstone with %s was written", name)
		} else if _, err := os.Stat(filepath.Join(d.State, FileName)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("a refused tombstone with %s still wrote the log", name)
		}
	}
	bad := tombstone()
	bad.Why = removedText
	if _, err := bad.Line(); !errors.Is(err, ErrHoldsRemoved) {
		t.Errorf("a tombstone holding its content: %v, want ErrHoldsRemoved", err)
	}
}

func mustJSON(t *testing.T, l Line) string {
	t.Helper()
	b, err := json.Marshal(l)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// One byte changed in a tombstone line, in a field it records or in its
// hash, and Verify names that line: the tombstone is a link like any
// other, never one the check passes over.
//
// What it costs when this fails: a tombstone can be rewritten to say
// another field, or another person, was erased, and the chain still reads
// as whole.
func TestTombstoneTamper(t *testing.T) {
	t.Parallel()
	b := threeLines(t)
	lines := bytes.Split(bytes.TrimSuffix(b, []byte("\n")), []byte("\n"))
	for name, c := range map[string]struct {
		at   string
		kind Kind
	}{
		"its why":  {`"why":"erasure-request"`, DigestKind},
		"its hash": {`"hash":"`, HashKind},
	} {
		tampered := bytes.Clone(lines[1])
		i := bytes.Index(tampered, []byte(c.at))
		if i < 0 {
			t.Fatalf("the tombstone line has no %s: %s", c.at, tampered)
		}
		i += len(c.at) - 2 // the why's last letter
		if c.kind == HashKind {
			i += 2 // the hash's first hex digit
		}
		tampered[i] = otherByte(tampered[i])
		log := bytes.Join([][]byte{lines[0], tampered, lines[2]}, []byte("\n"))
		rep, err := Verify(bytes.NewReader(append(log, '\n')))
		if err != nil {
			t.Fatal(err)
		}
		if rep.First == nil || rep.First.Line != 2 || rep.First.Kind != c.kind {
			t.Errorf("a byte of %s changed: first %+v, want line 2, %s", name, rep.First, c.kind)
		}
	}
}

// otherByte is a byte other than c, a hex digit where c is one.
func otherByte(c byte) byte {
	if c == '0' {
		return '1'
	}
	return '0'
}
