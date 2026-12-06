package contract

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// Class parses exactly the four names and orders them
// full > redacted > hash > pointer. No fifth name is taken, a near miss is
// refused with the name it was near, the zero class is none of them, and a
// class goes to text and back by its name.
//
// What it costs when this fails: a field tagged "none" or "redact" is kept
// at a class nobody chose, or a check that wants at least hash lets a
// pointer through.
func TestClassOrder(t *testing.T) {
	want := []string{"full", "redacted", "hash", "pointer"}
	var got []string
	for _, c := range Classes() {
		got = append(got, c.String())
	}
	if !slices.Equal(got, want) {
		t.Fatalf("the classes, most kept first: %v, want %v", got, want)
	}

	// exactly four: each name parses to its class, and nothing else does
	parsed := map[Class]bool{}
	for _, name := range want {
		c, err := ParseClass(name)
		if err != nil || c.String() != name || !c.Valid() {
			t.Errorf("ParseClass(%q) = %v, %v", name, c, err)
		}
		parsed[c] = true
	}
	if len(parsed) != 4 {
		t.Errorf("the four names parse to %d classes", len(parsed))
	}
	for _, bad := range []string{"none", "", "Full", "FULL", " full", "partial", "redact", "hashed", "ptr"} {
		if c, err := ParseClass(bad); err == nil {
			t.Errorf("ParseClass(%q) took a fifth class: %v", bad, c)
		}
	}
	n := 0
	for c := Class(0); c < 255; c++ {
		if c.Valid() {
			n++
		}
	}
	if n != 4 {
		t.Errorf("%d values are a valid class, want exactly four", n)
	}
	if Class(0).Valid() || Class(0).String() != "class(0)" {
		t.Errorf("the zero class reads as %q", Class(0))
	}

	// ordered from most kept to least
	for i, c := range Classes() {
		for j, o := range Classes() {
			if c.Keeps(o) != (i <= j) || (c > o) != (i < j) {
				t.Errorf("%s against %s: keeps %v, greater %v", c, o, c.Keeps(o), c > o)
			}
		}
	}
	if Class(0).Keeps(Pointer) || Full.Keeps(Class(0)) {
		t.Error("the zero class keeps something, or is kept")
	}
}

// A class is read and written by its name: a near miss is refused with the
// class it was near, and a Tag goes to JSON and back with its class's name,
// a class of none refused both ways.
//
// What it costs when this fails: a typo in skein.toml is a refusal with no
// hint, or a record's tag is written as a number another reader can't map.
func TestAClassIsReadAndWrittenByItsName(t *testing.T) {
	// a near miss names the class it was near
	if _, err := ParseClass("redact"); err == nil || !strings.Contains(err.Error(), "Did you mean redacted?") {
		t.Errorf("redact: %v", err)
	}
	if _, err := ParseClass("none"); err == nil || !strings.Contains(err.Error(), "one of full, redacted, hash, pointer") {
		t.Errorf("none: %v", err)
	}

	// to text and back, through a Tag
	b, err := json.Marshal(Tag{Class: Hash, Region: "eu"})
	if err != nil || string(b) != `{"class":"hash","region":"eu"}` {
		t.Errorf("a tag as JSON: %s %v", b, err)
	}
	var tag Tag
	if err := json.Unmarshal([]byte(`{"class":"pointer"}`), &tag); err != nil || tag != (Tag{Class: Pointer}) {
		t.Errorf("a tag read back: %+v %v", tag, err)
	}
	if err := json.Unmarshal([]byte(`{"class":"none"}`), &tag); err == nil {
		t.Error("a tag of class none was read")
	}
	if _, err := json.Marshal(Tag{}); err == nil {
		t.Error("an untagged class was written")
	}
}
