package cswap

import (
	"reflect"
	"strings"
	"testing"
	"unicode"
)

// credentialWords are the parts of a field name that hold a credential.
var credentialWords = []string{"token", "key", "secret", "password", "credential", "oauth"}

// credentialFields is every field under t, down to the leaves through pointers, slices, arrays,
// maps and the module's and unnamed nested structs, whose name holds a credential's word, as
// Type.Field paths. A named type outside the module (time.Time) is a leaf.
func credentialFields(t reflect.Type, at string, seen map[reflect.Type]bool) []string {
	switch t.Kind() {
	case reflect.Pointer, reflect.Slice, reflect.Array:
		return credentialFields(t.Elem(), at, seen)
	case reflect.Map:
		return append(credentialFields(t.Key(), at+"[key]", seen), credentialFields(t.Elem(), at+"[]", seen)...)
	case reflect.Struct:
	default:
		return nil
	}
	if seen[t] || (t.Name() != "" && !strings.HasPrefix(t.PkgPath(), "github.com/birdtable/skein/")) {
		return nil
	}
	seen[t] = true
	var out []string
	for i := range t.NumField() {
		f := t.Field(i)
		if holdsCredential(f.Name) {
			out = append(out, at+"."+f.Name)
		}
		out = append(out, credentialFields(f.Type, at+"."+f.Name, seen)...)
	}
	return out
}

// holdsCredential is whether a field's name holds a credential's word: a long one anywhere in
// it ("OAuth", "RefreshToken"), and "key" as a word of its own ("APIKey", never "Monkey").
func holdsCredential(name string) bool {
	low := strings.ToLower(name)
	for _, w := range credentialWords {
		if len(w) > 3 && strings.Contains(low, w) {
			return true
		}
	}
	for _, part := range nameParts(name) {
		if part == "key" {
			return true
		}
	}
	return false
}

// nameParts is a Go name in lower-case words: "OAuthToken" is oauth and token, "APIKey" api
// and key.
func nameParts(name string) []string {
	var out []string
	cur := []rune{}
	rs := []rune(name)
	for i, r := range rs {
		next := i+1 < len(rs) && unicode.IsLower(rs[i+1])
		if unicode.IsUpper(r) && len(cur) > 0 && (unicode.IsLower(cur[len(cur)-1]) || next) {
			out = append(out, strings.ToLower(string(cur)))
			cur = cur[:0]
		}
		cur = append(cur, r)
	}
	if len(cur) > 0 {
		out = append(out, strings.ToLower(string(cur)))
	}
	return out
}

// R6: no function of the reader returns a credential. Everything Read gives, and the Source
// port and the Fake give with it, is walked down to its leaves (slices, maps, pointers and
// nested structs), and no field's name holds a token, a key, a secret, a password, a credential
// or an OAuth grant (#796). The scan is held to find one: a field so named, at any depth, is
// named back.
//
// What it costs when this fails: a field added to an account's reading carries the login cswap
// keeps beside the usage, and the view, a log or a note sends it off the machine.
func TestTheReaderReturnsNoCredential(t *testing.T) {
	for _, v := range []any{Report{}, Account{}, Fake{}} {
		ty := reflect.TypeOf(v)
		if got := credentialFields(ty, ty.Name(), map[reflect.Type]bool{}); len(got) > 0 {
			t.Errorf("%s returns a credential's field: %s (R6)", ty.Name(), strings.Join(got, ", "))
		}
	}
	type inner struct{ RefreshToken string }
	type planted struct {
		Rows  []map[string]*inner
		OAuth struct{ APIKey string }
	}
	got := credentialFields(reflect.TypeOf(planted{}), "planted", map[reflect.Type]bool{})
	for _, want := range []string{"planted.Rows[].RefreshToken", "planted.OAuth", "planted.OAuth.APIKey"} {
		if !strings.Contains(strings.Join(got, " "), want) {
			t.Errorf("the scan missed %s: %v", want, got)
		}
	}
	if parts := strings.Join(nameParts("SessionReset"), " "); parts != "session reset" {
		t.Errorf("nameParts(SessionReset) = %q", parts)
	}
}
