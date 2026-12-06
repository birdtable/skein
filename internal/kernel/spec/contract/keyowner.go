package contract

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// KeyOwner checks the promises of spec.KeyOwner (P12) against
// r, which owns exactly the keys want names: a runtime declares its block's
// keys, each once, named and typed, a string key's words only where its type
// is a string; it takes a block of its own keys whole, and refuses a key it
// does not own, a value of another type and a word outside the allowed ones,
// naming the key and what it expected. want is the caller's own list, so a
// key dropped from OwnedKeys, or one added there by mistake, fails by name.
func KeyOwner(t *testing.T, r spec.KeyOwner, want ...string) {
	t.Helper()
	keys := r.OwnedKeys()
	if len(keys) == 0 {
		t.Fatal("OwnedKeys names no key: a runtime with no block declares none and is no KeyOwner")
	}
	owned := make([]string, len(keys))
	for i, k := range keys {
		owned[i] = k.Name
	}
	for _, w := range want {
		if !slices.Contains(owned, w) {
			t.Errorf("OwnedKeys lacks %s: the runtime's block holds it, so it owns it", w)
		}
	}
	for _, o := range owned {
		if !slices.Contains(want, o) {
			t.Errorf("OwnedKeys holds %s, which the runtime's block does not", o)
		}
	}
	whole := map[string]any{}
	seen := map[string]bool{}
	for _, k := range keys {
		if k.Name == "" || seen[k.Name] {
			t.Errorf("key %q is empty or named twice", k.Name)
		}
		seen[k.Name] = true
		if len(k.Allowed) > 0 && k.Type != spec.KeyString {
			t.Errorf("%s: allowed words on a %s", k.Name, k.Type)
		}
		whole[k.Name], _ = sample(k)
	}
	if f := r.CheckBlock(whole); len(f) != 0 {
		t.Errorf("a block of its own keys, each a value it takes, has findings: %v", f)
	}
	if f := r.CheckBlock(map[string]any{}); len(f) != 0 {
		t.Errorf("an empty block has findings: %v", f)
	}
	unknown := maps.Clone(whole)
	unknown["no_such_key"] = true
	if f := r.CheckBlock(unknown); len(f) != 1 || f[0].Key != "no_such_key" || f[0].Expected == "" {
		t.Errorf("a key it does not own: findings %v, want one naming no_such_key and what it expected", f)
	}
	for _, k := range keys {
		checkWrong(t, r, whole, k)
	}
}

// checkWrong puts a value of another type, and a word outside the allowed
// ones, under k in a block of r's own keys, and wants one finding naming k.
func checkWrong(t *testing.T, r spec.KeyOwner, whole map[string]any, k spec.OwnedKey) {
	t.Helper()
	_, wrong := sample(k)
	block := maps.Clone(whole)
	block[k.Name] = wrong
	if f := r.CheckBlock(block); len(f) != 1 || f[0].Key != k.Name || f[0].Expected == "" {
		t.Errorf("%s holding %v: findings %v, want one naming %s and what it expected", k.Name, wrong, f, k.Name)
	}
	if len(k.Allowed) > 0 {
		block[k.Name] = "not-one-of-them"
		if f := r.CheckBlock(block); len(f) != 1 || f[0].Key != k.Name || !strings.Contains(f[0].Expected, k.Allowed[0]) {
			t.Errorf("%s holding a word outside %v: findings %v, want one naming the words", k.Name, k.Allowed, f)
		}
	}
}

// sample is a value k takes, as TOML decodes one, and a value of another
// type.
func sample(k spec.OwnedKey) (good, wrong any) {
	switch k.Type {
	case spec.KeyBool:
		return true, "yes"
	case spec.KeyInt:
		return int64(3), "3"
	case spec.KeyList:
		return []any{"docs"}, "docs"
	case spec.KeyString:
	}
	if len(k.Allowed) > 0 {
		return k.Allowed[0], int64(1)
	}
	return "a value", int64(1)
}
