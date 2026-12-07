package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Test 20 (#3450 B1): the parity stamp, scripts/parity-stamp in Go, passes
// while the reference, its checker, the palette and the parity's matrix are
// those a full pass stamped, names the one that moved, and is written only
// when one did. A size added to the matrix is one that moved (#3566). Every
// stamp here is the test's own: the clone's committed stamp is the
// parity-stamp member's to hold (task verify), since only a full parity run
// writes it, and a change that needs one leaves verify red on the stamp until
// that run, never the go tests.
//
// What it costs when this fails: a design change merges with no full parity
// behind it, or every verify is red on a stamp nothing changed.
func TestTheParityStampHoldsTheReferenceItWasWrittenFor(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for _, f := range stampHeld() {
		write(t, dir, f, "the first "+f+"\n")
	}
	write(t, dir, "internal/surfaces/view/web/dist/index.html", "<p>page</p>\n")
	var out bytes.Buffer
	if got := stampWrite(dir, "40", "abc1234", &lines{w: &out}, &lines{w: io.Discard}); got != 0 {
		t.Fatalf("stamp write: exit %d\n%s", got, out.String())
	}
	if got := stampCheck(dir, &lines{w: &out}); got != 0 {
		t.Errorf("a stamp just written: exit %d\n%s", got, out.String())
	}
	out.Reset()
	if stampWrite(dir, "40", "def5678", &lines{w: &out}, &lines{w: io.Discard}); !strings.Contains(out.String(), "left as it is") {
		t.Errorf("a second write with nothing changed rewrote the stamp:\n%s", out.String())
	}
	// The control: the palette moves, and the check names it.
	palette := stampHeld()[2]
	write(t, dir, palette, "a new palette\n")
	out.Reset()
	if got := stampCheck(dir, &lines{w: &out}); got != 1 || !strings.Contains(out.String(), palette) {
		t.Errorf("a changed palette: exit %d, want 1 naming %s\n%s", got, palette, out.String())
	}
	// The control for #3566: the palette back as stamped, a size added to the matrix, and the
	// check names the matrix.
	write(t, dir, palette, "the first "+palette+"\n")
	matrix := "e2e/parity/matrix.json"
	write(t, dir, matrix, "the first "+matrix+"\n[3840, 2160]\n")
	out.Reset()
	if got := stampCheck(dir, &lines{w: &out}); got != 1 || !strings.Contains(out.String(), matrix) || strings.Contains(out.String(), palette) {
		t.Errorf("a size added to the matrix: exit %d, want 1 naming %s alone\n%s", got, matrix, out.String())
	}
}

// Test 21 (#3450 B1, X-196): a proof refuses a browser Playwright has not
// installed, naming it and the line that installs it, and never installs one.
//
// What it costs when this fails: a proof installs a browser in its middle,
// minutes it did not plan for, or runs a journey that cannot start.
func TestAMissingBrowserIsNamedWithItsInstall(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, "chromium_headless_shell-1200"), 0o750); err != nil {
		t.Fatal(err)
	}
	if got := browsers(home, []string{"chromium"}, &lines{w: io.Discard}); got != 0 {
		t.Errorf("chromium installed: exit %d, want 0", got)
	}
	var out bytes.Buffer
	if got := browsers(home, []string{"chromium", "webkit"}, &lines{w: &out}); got != 1 || !strings.Contains(out.String(), "webkit not installed") ||
		!strings.Contains(out.String(), "playwright install --only-shell chromium webkit") {
		t.Errorf("the control, webkit missing: exit %d, want 1 naming webkit and its install\n%s", got, out.String())
	}
}

// Test 22 (#3450 B1): THIRD_PARTY_NOTICES holds each module's licence once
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
	want := "The modules skein and skein-engine link on linux/amd64 darwin/arm64, each with its licence, as go-licenses read them at the release.\n" +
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

// Test 23 (#3450 B1): a member that reads the page is skipped when the change
// reaches none, saying so, and a member that does not is never skipped for it.
//
// What it costs when this fails: a docs change waits minutes on the journeys,
// or a Go change runs no race because it reaches no page.
func TestAPageMemberIsSkippedWhenTheChangeReachesNoPage(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	c := cfg{out: dir, members: write(t, dir, "members.yaml", "format: 1\nmembers:\n"+
		member("smoke", "verify", 90, ", page: true")+member("race", "verify", 120, ""))}
	var out bytes.Buffer
	if got := skip(c, "smoke", "darwin", push{"full", true}, &lines{w: &out}, &lines{w: io.Discard}); got != 0 || !strings.Contains(out.String(), "reaches no page") {
		t.Errorf("smoke, no page reached: exit %d, want 0 (skip) saying why\n%s", got, out.String())
	}
	if got := skip(c, "smoke", "darwin", push{"full", false}, &lines{w: io.Discard}, &lines{w: io.Discard}); got != 1 {
		t.Errorf("the control, smoke with the page reached: exit %d, want 1 (run)", got)
	}
	if got := skip(c, "race", "darwin", push{"full", true}, &lines{w: io.Discard}, &lines{w: io.Discard}); got != 1 {
		t.Errorf("race, which reads no page, with no page reached: exit %d, want 1 (run)", got)
	}
}

// Test 24 (#3450 B1): judge, for a run of members by themselves, is 1 when one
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

// X-196: no member installs a browser. Each that runs one asks gate browsers
// first, which names what is missing and the line that installs it, and stops;
// an install is a line in that message, never a step of a run.
//
// What it costs when this fails: a proof downloads a browser in its middle,
// at a version the run did not choose, or fails minutes in on a missing one.
func TestNoMemberInstallsABrowser(t *testing.T) {
	t.Parallel()
	text := read(t, "Taskfile.yml")
	if strings.Contains(text, "playwright install") {
		t.Error("the Taskfile installs a browser: gate browsers names the install line instead (X-196)")
	}
	runners := 0
	for l := range strings.SplitSeq(text, "\n") {
		if !strings.Contains(l, "playwright test") && !strings.Contains(l, "view-run.mjs") && !strings.Contains(l, "page/run.mjs") {
			continue
		}
		runners++
		if !strings.Contains(l, "{{.GATE}} browsers ") && !strings.Contains(prev(text, l), "{{.GATE}} browsers ") {
			t.Errorf("a browser run checks no browser first: %s", strings.TrimSpace(l))
		}
	}
	if runners == 0 {
		t.Fatal("no browser run found in the Taskfile")
	}
}

// prev is the line before the first line of text that equals l, or "".
func prev(text, l string) string {
	ls := strings.Split(text, "\n")
	for i := 1; i < len(ls); i++ {
		if ls[i] == l {
			return ls[i-1]
		}
	}
	return ""
}

// X-175: web-install names a Node below 24 in one line, the Node found and the
// one needed, before any npm runs, as make deps did. v20 is the Linux box's
// system Node.
//
// What it costs when this fails: the Linux box's proof runs for minutes before
// ts-resolve exits 2 on its Node 20, or npm ci runs with a Node the page cannot use.
func TestWebInstallRefusesAnOldNodeBeforeNpm(t *testing.T) {
	t.Parallel()
	for have, want := range map[string]int{"v24.0.0\n": 0, "v25.1.2": 0, "v20.11.0\n": 1, "": 1, "garbage": 1} {
		var out bytes.Buffer
		if got := nodeOK(have, &lines{w: &out}); got != want {
			t.Errorf("node %q: exit %d, want %d", have, got, want)
		}
		if want == 1 && (strings.Count(out.String(), "\n") != 1 || !strings.Contains(out.String(), "24 or newer")) {
			t.Errorf("node %q: said %q, not one line naming the Node needed", have, out.String())
		}
	}
	var out bytes.Buffer
	nodeOK("v20.11.0", &lines{w: &out})
	if !strings.Contains(out.String(), "Node 20.11.0 is on PATH") {
		t.Errorf("the line does not name the Node found: %q", out.String())
	}
	text := read(t, "Taskfile.yml")
	i := strings.Index(text, "ID: web-install, CMD: ")
	if i < 0 {
		t.Fatal("the Taskfile has no web-install member")
	}
	line, _, _ := strings.Cut(text[i:], "\n")
	check, ci := strings.Index(line, `{{.G}} node "$({{.NODE}} --version`), strings.Index(line, " ci ")
	if check < 0 || ci < 0 || check > ci || !strings.Contains(line[check:ci], "&&") {
		t.Errorf("web-install does not check the Node before npm ci: %s", line)
	}
}
