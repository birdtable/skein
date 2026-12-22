package hook

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A watched file is known by any spelling of its path: with / for the
// separator, uncleaned, or by a second name of the same file. Another file,
// a name that is not there and an empty name are not it.
//
// What it costs when this fails: the runtime reports the agent's wake file
// with / where skein wrote \, the hook takes it for a stranger's file, and
// a note or a stand-down request is never delivered.
func TestAWatchedFileIsKnownByAnySpellingOfItsPath(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	wake := filepath.Join(dir, "agents", "hub", "wake")
	other := filepath.Join(dir, "agents", "hub", "other")
	if err := os.MkdirAll(filepath.Dir(wake), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{wake, other} {
		if err := os.WriteFile(f, []byte(f), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	second := filepath.Join(dir, "second-name")
	if err := os.Link(wake, second); err != nil {
		t.Fatalf("a second name of the file: %v", err)
	}
	cases := []struct {
		what string
		a, b string
		same bool
	}{
		{"itself", wake, wake, true},
		{"with / for the separator", wake, filepath.ToSlash(wake), true},
		{"with / on both", filepath.ToSlash(wake), filepath.ToSlash(wake), true},
		{"not cleaned", wake, filepath.Join(dir, "agents", "hub") + string(filepath.Separator) + "." + string(filepath.Separator) + "wake", true},
		{"through a folder and back", wake, strings.Join([]string{dir, "agents", "..", "agents", "hub", "wake"}, "/"), true},
		{"a second name of the file", wake, second, true},
		{"another file", wake, other, false},
		{"another file with / for the separator", wake, filepath.ToSlash(other), false},
		{"a name that is not there", wake, filepath.Join(dir, "agents", "hub", "gone"), false},
		{"two names that are not there", filepath.Join(dir, "gone"), filepath.Join(dir, "Gone"), false},
		{"no name", wake, "", false},
	}
	if len(cases) == 0 {
		t.Fatal("no case was read")
	}
	for _, tc := range cases {
		if got := sameFile(tc.a, tc.b); got != tc.same {
			t.Errorf("%s: sameFile(%q, %q) = %v, want %v", tc.what, tc.a, tc.b, got, tc.same)
		}
		if got := sameFile(tc.b, tc.a); got != tc.same {
			t.Errorf("%s, turned round: sameFile(%q, %q) = %v, want %v", tc.what, tc.b, tc.a, got, tc.same)
		}
	}
}

// A name in another case is the watched file exactly where the file system
// says the two names are one file, and nowhere else.
//
// What it costs when this fails: on a file system that keeps case apart a
// stranger's file wakes the agent, or on one that does not a drive letter
// in another case loses the wake.
func TestAnotherCaseIsTheFileOnlyWhereTheFileSystemSaysSo(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	wake := filepath.Join(dir, "wake")
	if err := os.WriteFile(wake, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	upper := filepath.Join(dir, "WAKE")
	_, err := os.Stat(upper)
	folds := err == nil
	if got := sameFile(wake, upper); got != folds {
		t.Errorf("sameFile(%q, %q) = %v on a file system where the second name is there: %v", wake, upper, got, folds)
	}
}
