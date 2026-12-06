// Package version builds a configuration's version id. Its tests hold the
// builder to a reference builder written here.
package version

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// inputs are what a version id is built from, as testdata holds them.
type inputs = Inputs

const unread = Unread

// builders are the version builders the rules hold: the reference, which
// fixes the rules and the testdata, and ID, the one skein records.
var builders = map[string]func(inputs) string{
	"reference": referenceID,
	"id":        ID,
}

// referenceID is the rules as plainly as they can be written: the canonical
// JSON of the config, each instruction's level and digest with its path left
// out, and the runtime's name and version, unread where it is "", as the
// full sha256 in hex.
func referenceID(in inputs) string {
	type kept struct{ Level, Digest string }
	ins := make([]kept, len(in.Instructions))
	for i, x := range in.Instructions {
		ins[i] = kept{x.Level, x.Digest}
	}
	v := in.Runtime.Version
	if v == "" {
		v = unread
	}
	b, err := json.Marshal(struct {
		Config       map[string]any
		Instructions []kept
		Runtime      [2]string
	}{in.Config, ins, [2]string{in.Runtime.Name, v}})
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func load(t *testing.T, name string) inputs {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	var in inputs
	if err := json.Unmarshal(b, &in); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return in
}

var hexID = regexp.MustCompile(`^[0-9a-f]{12,64}$`)

// The three rules a version id keeps: one configuration on two
// machines is one id, its instruction files at other paths with the same
// digests; a changed digest is another id; and a runtime whose version could
// not be read hashes the word unread, so it is never the id of a read one
// (R5). Each builder in builders is held to them.
//
// What it costs when this fails: the same roster on the Mac and on the Linux
// box records two config ids and every start looks like a change, an edited
// role card keeps its old id and nothing says it moved, or a start whose
// runtime was unread passes for the one that was read.
func TestVersionRules(t *testing.T) {
	a, b := load(t, "inputs-a.json"), load(t, "inputs-b.json")
	if a.Instructions[0].Path == b.Instructions[0].Path || a.Instructions[0].Digest != b.Instructions[0].Digest {
		t.Fatal("testdata: inputs-a and inputs-b must hold one digest at two paths")
	}
	for name, id := range builders {
		t.Run(name, func(t *testing.T) {
			if id == nil {
				t.Fatal("a builder in builders is nil")
			}
			ida, idb := id(a), id(b)
			if !hexID.MatchString(ida) {
				t.Fatalf("id %q is not 12 to 64 hex characters", ida)
			}
			if ida != idb {
				t.Errorf("one configuration with its files at two paths: %s and %s, want one id (paths are left out)", ida, idb)
			}
			changed := load(t, "inputs-b.json")
			changed.Instructions[1].Digest = "0000000000000000000000000000000000000000000000000000000000000000"
			if id(changed) == idb {
				t.Errorf("a changed instruction digest kept the id %s (digests are kept in)", idb)
			}
			blank := load(t, "inputs-a.json")
			blank.Runtime.Version = ""
			word := load(t, "inputs-a.json")
			word.Runtime.Version = unread
			if id(blank) == ida {
				t.Errorf("an unread runtime version gave the id of a read one, %s", ida)
			}
			if id(blank) != id(word) {
				t.Errorf("an unread runtime version is not hashed as the word %q: %s against %s", unread, id(blank), id(word))
			}
		})
	}
}
