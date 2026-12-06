package main

import (
	"bytes"
	"io"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// Test (Refs #896): gate tempdirs holds each test file to its
// row in the baseline. A new file with one bare temp folder call and no row
// is red, naming the helper, so a new test never edits the baseline; a file
// at its row passes, one below it is red, saying to lower it, and a row
// whose file is gone is red, so the baseline only falls. A comment that
// names t.TempDir() is not a call, a file on the helper passes with no row,
// and a row that is not "<count> <path> [word]" refuses.
//
// What it costs when this fails: a test that builds a path from TMPDIR as it
// is set lands, and the next proof under a linked TMPDIR (a Mac's /tmp) goes
// red on a path the code printed with its links followed.
func TestATestFileHoldsToItsTempDirRow(t *testing.T) {
	t.Parallel()
	// the calls are spelt in two pieces, so this file is not itself a file of bare calls
	const temp, mkdir = ".Temp" + "Dir()", "os.Mkdir" + "Temp(\"\""
	const bare = "package x\n\nfunc TestX(t *testing.T) { dir := t" + temp + "; _ = dir }\n"
	for _, c := range []struct {
		name, baseline string
		files          map[string]string
		changed        []string
		code           int
		says           string
	}{
		{name: "a new file with a bare call and no row is red, naming the helper", baseline: "# rows\n",
			files: map[string]string{"a/new_test.go": bare}, changed: []string{"a/new_test.go"}, code: 1,
			says: "a/new_test.go makes 1 temp folders with t" + temp + ", os" + temp + " or " + mkdir + ", ...), and its row allows 0: use isolate.TempDir(t)"},
		{name: "a new file on the helper passes with no row", baseline: "# rows\n",
			files:   map[string]string{"a/new_test.go": "package x\n\n// not t" + temp + ", which a comment may name\nfunc TestX(t *testing.T) { _ = isolate.TempDir(t) }\n"},
			changed: []string{"a/new_test.go", "a/x.go"}, says: "within its row"},
		{name: "a file at its row passes", baseline: "2 a/old_test.go link\n",
			files: map[string]string{"a/old_test.go": bare + "func f(b *testing.B) string { return b" + temp + " }\n"}, says: "within its row"},
		{name: "a file above its row is red", baseline: "1 a/old_test.go\n",
			files: map[string]string{"a/old_test.go": bare + "func g() { " + mkdir + ", \"x\"); os" + temp + " }\n"}, changed: []string{"a/old_test.go"}, code: 1,
			says: "a/old_test.go makes 3 temp folders"},
		{name: "a file below its row is red, saying to lower it", baseline: "3 a/old_test.go\n",
			files: map[string]string{"a/old_test.go": bare}, code: 1, says: "lower its row to 1"},
		{name: "a row whose file is gone is red", baseline: "1 a/gone_test.go\n", code: 1,
			says: "a/gone_test.go has a row in gate/tempdirs.txt and is gone: remove its row"},
		{name: "a row that is not a count and a path refuses", baseline: "0 a/old_test.go\n",
			files: map[string]string{"a/old_test.go": bare}, code: 1, says: "is not \"<count> <path> [word]\""},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			dir := isolate.TempDir(t)
			write(t, dir, "gate/tempdirs.txt", c.baseline)
			for name, text := range c.files {
				write(t, dir, name, text)
			}
			var out bytes.Buffer
			got := tempdirs(dir, "gate/tempdirs.txt", c.changed, &lines{w: &out}, &lines{w: &out})
			if got != c.code || !strings.Contains(out.String(), c.says) {
				t.Errorf("exit %d, want %d saying %q\n%s", got, c.code, c.says, out.String())
			}
		})
	}
}

// Test (Refs #896): the committed baseline is the tree's count: each row's
// file holds exactly the bare calls its row says. With TestATestFileHoldsToItsTempDirRow
// and the push member over the changed files, a call can't be added unseen.
//
// What it costs when this fails: a row above its file's count hides a new
// bare call in that file, or a stale row reds every push that touches it.
func TestEveryTempDirRowIsItsFilesCount(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	if got := tempdirs(root(t), "gate/tempdirs.txt", nil, &lines{w: &out}, &lines{w: io.Discard}); got != 0 {
		t.Errorf("gate/tempdirs.txt is not the tree's count:\n%s", out.String())
	}
}

// Test (Refs #896): tempdirs -write writes the list from the tree with the
// check's own count. It keeps the header and a row's word after its path,
// even where the file no longer makes a link. A file new to the list takes
// "link" when it makes one. A file at 0 is dropped, and so is a gone file. A
// file the check would not read (not a _test.go, or under testdata) gets no
// row. The check then passes over the same files.
//
// What it costs when this fails: the list is counted one way and held
// another, so the recount after a drain reds every push that touches a file.
func TestTheTempDirsListIsWrittenByTheMembersOwnCount(t *testing.T) {
	t.Parallel()
	const temp = ".Temp" + "Dir()"
	dir := isolate.TempDir(t)
	write(t, dir, "gate/tempdirs.txt", "# the header\n# kept\n1 a/kept_test.go link\n9 a/stale_test.go\n4 a/zero_test.go\n")
	write(t, dir, "a/kept_test.go", "package a\n\nfunc k(t *testing.T) { _ = t"+temp+" }\n")
	write(t, dir, "a/two_test.go", "package a\n\nfunc f(t *testing.T) { _, _ = t"+temp+", t"+temp+"; os.Symlink(\"a\", \"b\") }\n")
	write(t, dir, "a/zero_test.go", "package a\n\nfunc g(t *testing.T) { _ = isolate.TempDir(t) }\n")
	write(t, dir, "a/code.go", "package a\n\nfunc h(t *testing.T) { _ = t"+temp+" }\n")
	write(t, dir, "a/testdata/x/y_test.go", "package y\n\nfunc h(t *testing.T) { _ = t"+temp+" }\n")
	paths := []string{"a/kept_test.go", "a/two_test.go", "a/zero_test.go", "a/code.go", "a/testdata/x/y_test.go", "a/gone_test.go", "a/two_test.go"}
	var out bytes.Buffer
	if got := tempdirsWrite(dir, "gate/tempdirs.txt", paths, &lines{w: &out}, &lines{w: &out}); got != 0 || !strings.Contains(out.String(), "holds 3 bare calls in 2 files") {
		t.Fatalf("write: exit %d\n%s", got, out.String())
	}
	if got, want := textOf(t, dir+"/gate/tempdirs.txt"), "# the header\n# kept\n1 a/kept_test.go link\n2 a/two_test.go link\n"; got != want {
		t.Errorf("the list is\n%q\nwant\n%q", got, want)
	}
	out.Reset()
	if got := tempdirs(dir, "gate/tempdirs.txt", paths, &lines{w: &out}, &lines{w: &out}); got != 0 {
		t.Errorf("the check over the written list: exit %d\n%s", got, out.String())
	}
}

// Test (Refs #896): a row edited by hand below its file's count is raised
// only by -write. The check reds it, naming the file, and leaves the list as
// it was, so a push never moves the list on its own.
//
// What it costs when this fails: the check writes the list, so a bare call
// added to a rowed file raises its row and passes.
func TestALowRowIsRaisedOnlyByWrite(t *testing.T) {
	t.Parallel()
	const temp = ".Temp" + "Dir()"
	dir := isolate.TempDir(t)
	const low = "# rows\n1 a/old_test.go\n"
	write(t, dir, "gate/tempdirs.txt", low)
	write(t, dir, "a/old_test.go", "package a\n\nfunc f(t *testing.T) { _, _, _ = t"+temp+", t"+temp+", t"+temp+" }\n")
	paths := []string{"a/old_test.go"}
	var out bytes.Buffer
	if got := tempdirs(dir, "gate/tempdirs.txt", paths, &lines{w: &out}, &lines{w: &out}); got != 1 || !strings.Contains(out.String(), "a/old_test.go makes 3 temp folders") {
		t.Errorf("the check over a low row: exit %d, want 1 naming the file\n%s", got, out.String())
	}
	if got := textOf(t, dir+"/gate/tempdirs.txt"); got != low {
		t.Errorf("the check changed the list to %q", got)
	}
	out.Reset()
	if got := tempdirsWrite(dir, "gate/tempdirs.txt", paths, &lines{w: &out}, &lines{w: &out}); got != 0 {
		t.Fatalf("write: exit %d\n%s", got, out.String())
	}
	if got := textOf(t, dir+"/gate/tempdirs.txt"); got != "# rows\n3 a/old_test.go\n" {
		t.Errorf("-write left the list as %q, want the row raised to 3", got)
	}
}
