package version

import (
	"bytes"
	"encoding/json"
	"regexp"
	"slices"
	"testing"
)

var sixteenHex = regexp.MustCompile(`^[0-9a-f]{16}$`)

// pinnedA is inputs-a.json's id. It moves only when the canonical form does,
// and then every recorded version reads as new: change it on purpose or not
// at all.
const pinnedA = "151f5a6265586e0c"

// The id's shape: 16 hex characters over a canonical form that holds every
// kind of part, the hooks, rules and template as their empty parts while
// they have no source, each part with all six fields. A source added later
// changes the id's value and never its shape.
//
// What it costs when this fails: a version recorded before hooks, rules or
// the template are read has an id of another shape than one recorded after,
// and the two cannot be compared.
func TestVersionShape(t *testing.T) {
	t.Parallel()
	a := load(t, "inputs-a.json")
	id := ID(a)
	if !sixteenHex.MatchString(id) {
		t.Fatalf("id %q is not 16 hex characters", id)
	}
	if id != pinnedA {
		t.Errorf("inputs-a.json's id is %s, want %s: the canonical form moved", id, pinnedA)
	}

	var parts []map[string]string
	if err := json.Unmarshal(Canonical(Parts(a)), &parts); err != nil {
		t.Fatalf("the canonical form is not a JSON array of parts: %v", err)
	}
	seen := map[Kind]int{}
	for _, p := range parts {
		if len(p) != 6 {
			t.Errorf("part %v has %d fields, want all 6 written", p, len(p))
		}
		seen[Kind(p["part_kind"])]++
	}
	for _, k := range Kinds() {
		if seen[k] == 0 {
			t.Errorf("the canonical form has no %s part", k)
		}
	}
	for _, k := range []Kind{KindHook, KindRule, KindTemplate} {
		want := []byte(`{"part_kind":"` + string(k) + `","name":"","digest":"","level":"","mode":"","value_digest":""}`)
		if !bytes.Contains(Canonical(Parts(a)), want) {
			t.Errorf("no empty %s part in the canonical form, want %s", k, want)
		}
	}

	full := load(t, "inputs-a.json")
	full.Hooks = []Hook{{Name: "pre-push", Digest: "ab", Mode: "block"}}
	full.Rules = []Rule{{Key: "guards.cap", Level: "machine", ValueDigest: "cd"}}
	full.Template = &Template{Name: "solo", Version: "1", Digest: "ef"}
	if ID(full) == id {
		t.Error("a hook, a rule and a template kept the id of none")
	}
	if !sixteenHex.MatchString(ID(full)) {
		t.Errorf("id %q with every source is not 16 hex characters", ID(full))
	}
	for _, p := range Parts(full) {
		if p == (Part{Kind: p.Kind}) && slices.Contains([]Kind{KindHook, KindRule, KindTemplate}, p.Kind) {
			t.Errorf("an empty %s part is kept beside one read", p.Kind)
		}
	}
}

// Parts in another order are one canonical form, so the order a reader
// meets the files in never moves the id.
func TestCanonicalIsOrderFree(t *testing.T) {
	t.Parallel()
	ps := Parts(load(t, "inputs-a.json"))
	rev := slices.Clone(ps)
	slices.Reverse(rev)
	if !bytes.Equal(Canonical(ps), Canonical(rev)) {
		t.Errorf("parts in reverse order gave another canonical form:\n%s\n%s", Canonical(ps), Canonical(rev))
	}
}
