package main

import (
	"bytes"
	"io"
	"path/filepath"
	"strings"
	"testing"
)

// Test 22: THIRD_PARTY_NOTICES holds each module's licence once
// across the targets, then every other notice or licence file beside it, as
// the Makefile's awk and sort wrote it, then each --after file as it is: the
// licence files of DuckDB's library, which no module shows.
//
// What it costs when this fails: an archive ships a module's licence twice,
// or leaves out the NOTICE an Apache licence asks to be carried, or the
// licences of what a linked C library holds.
func TestTheNoticesHoldEachLicenceOnceAndTheFilesBesideIt(t *testing.T) {
	t.Parallel()
	dir, mods := t.TempDir(), t.TempDir()
	lic := write(t, mods, "a/LICENSE", "the a licence\n")
	write(t, mods, "a/NOTICE", "the a notice\n")
	write(t, mods, "b/LICENSE", "the b licence\n")
	write(t, dir, "licences-linux-amd64", "== example.com/a (Apache-2.0)\n\nthe a licence\n\n== example.com/b (MIT)\n\nthe b licence\n")
	write(t, dir, "licences-linux-amd64.files", lic+"|example.com/a\n")
	// A line before a report's first module goes with the last module before it, as awk read the reports joined.
	write(t, dir, "licences-darwin-arm64", "\n== example.com/a (Apache-2.0)\n\nthe a licence\n")
	write(t, dir, "licences-darwin-arm64.files", lic+"|example.com/a\n")
	out := filepath.Join(dir, "THIRD_PARTY_NOTICES")
	after := write(t, mods, "notices-c.txt", "A C library's own files.\n\n== c/LICENSE\n\nthe c licence\n")
	var said bytes.Buffer
	if got := notices(dir, []string{"linux/amd64", "darwin/arm64"}, []string{after}, out, &lines{w: &said}, &lines{w: &said}); got != 0 {
		t.Fatalf("notices: exit %d\n%s", got, said.String())
	}
	text := textOf(t, out)
	want := "The modules skein, skein-engine, skein-hook and skein-database link on linux/amd64 darwin/arm64, each with its licence, as go-licenses read them at the release.\n" +
		"skein's own licence is LICENSE, and its notice NOTICE.\n\n" +
		"== example.com/a (Apache-2.0)\n\nthe a licence\n\n== example.com/b (MIT)\n\nthe b licence\n\n" +
		"\n== example.com/a (also NOTICE)\n\nthe a notice\n" +
		"\nA C library's own files.\n\n== c/LICENSE\n\nthe c licence\n"
	if text != want {
		t.Errorf("THIRD_PARTY_NOTICES:\n%s\nwant:\n%s", text, want)
	}
	if !strings.Contains(said.String(), "2 modules' licences and 1 more notice and licence files, then 1 files") {
		t.Errorf("the count: %s", said.String())
	}
}

// Test 24: judge, for a run of members by themselves, is 1 when one
// is red or left no result, and 0 when each is green or skipped.
//
// What it costs when this fails: goreleaser's before hook builds a release
// whose licences check was red, since a member alone never fails its task.
func TestJudgeIsRedWhenAMemberRunAloneIs(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	c := cfg{out: dir, members: write(t, dir, "members.yaml", "format: 1\nmembers:\n"+
		member("green", "release", 1, "")+member("red", "release", 1, "")+member("gone", "release", 1, ""))}
	write(t, dir, "green.rc", "0\n")
	write(t, dir, "red.rc", "1\n")
	for _, x := range []struct {
		ids  []string
		want int
	}{{[]string{"green"}, 0}, {[]string{"green", "red"}, 1}, {[]string{"gone"}, 1}, {[]string{"stray"}, 1}} {
		if got := judge(c, x.ids, &lines{w: io.Discard}, &lines{w: io.Discard}); got != x.want {
			t.Errorf("judge %v: exit %d, want %d", x.ids, got, x.want)
		}
	}
}
