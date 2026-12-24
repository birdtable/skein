package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A proof's go tier keeps what each package and test ended with under its tree,
// a flake retried green as pass, a red as fail. A tree that is not a whole hash writes nothing.
//
// What it costs when this fails: the next drain has no baseline to compare with, and a seat
// runs the five tiers again on a tree a proof already ran.
func TestTheGoTierKeepsItsResultsUnderItsTree(t *testing.T) {
	t.Parallel()
	// built into a folder, so go gives the program the system's own suffix
	built := t.TempDir()
	gate := filepath.Join(built, "gate")
	if out, code := isolate.Exec(t, root(t), nil, "", "go", "build", "-o", built+"/", "./internal/tooling/gate"); code != 0 {
		t.Fatalf("go build the gate: exit %d\n%s", code, out)
	}
	dir := plantModule(t, []string{"flaky", "steady", "broken"})
	env := append(testkit.Clean(os.Environ()), "GOWORK=off", "GOFLAGS=")
	results, tree := filepath.Join(t.TempDir(), "results"), strings.Repeat("ab", 20)
	out, code := isolate.Exec(t, dir, env, "", gate, "go", "--results", results, "--tree", tree, "-count=1", "./plant/...")
	if code != 1 || !strings.Contains(out, "results: "+filepath.Join(results, tree+".json")) {
		t.Fatalf("exit %d, want 1 and the results' path:\n%s", code, out)
	}
	rs, err := readResults(filepath.Join(results, tree+".json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ pkg, test, want string }{
		{"plant/flaky", "TestFlaky", "pass"}, {"plant/flaky", "", "pass"},
		{"plant/steady", "TestSteady", "pass"}, {"plant/steady", "", "pass"},
		{"plant/broken", "TestBroken", "fail"}, {"plant/broken", "", "fail"},
	} {
		p := rs.Packages[c.pkg]
		got := ""
		switch {
		case p != nil && c.test == "":
			got = p.Status
		case p != nil:
			got = p.Tests[c.test]
		}
		if got != c.want {
			t.Errorf("%s %s: %q, want %q", c.pkg, c.test, got, c.want)
		}
	}
	// control: a prefix of a tree is no tree, and nothing is written
	out, code = isolate.Exec(t, dir, env, "", gate, "go", "--results", results, "--tree", "abcdef1", "./plant/steady")
	if _, err := os.Stat(filepath.Join(results, "abcdef1.json")); code != 2 || err == nil {
		t.Errorf("a short tree: exit %d, file there %v:\n%s", code, err == nil, out)
	}
}

// Gate baseline says whether main's tree has its results (0 with the path, 1
// none, so the seat runs a baseline, 2 a file it cannot read or that names another tree), and
// gate compare names only the tests red on head and not on base: a red base shared is not the
// head's.
//
// What it costs when this fails: a landing re-runs a baseline main's tree already has, or a
// red the head brought is read as main's.
func TestABaselineIsFoundByItsTreeAndACompareNamesOnlyTheHeadsReds(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	tree, other := strings.Repeat("1", 40), strings.Repeat("2", 40)
	put := func(name string, rs Results) string {
		b, err := json.Marshal(rs)
		if err != nil {
			t.Fatal(err)
		}
		return write(t, dir, name, string(b))
	}
	results := func(tree string, pkgs map[string]*pkgResult) Results {
		return Results{Format: 1, Tree: tree, Packages: pkgs}
	}
	gate := func(args ...string) (string, int) {
		var b bytes.Buffer
		code := run(args, &b, &b)
		return b.String(), code
	}

	if out, code := gate("baseline", tree, "--results", dir); code != 1 || !strings.Contains(out, "no baseline") {
		t.Errorf("none: exit %d:\n%s", code, out)
	}
	base := put(tree+".json", results(tree, map[string]*pkgResult{
		"a": {Status: "fail", Tests: map[string]string{"TestA": "pass", "TestOld": "fail"}},
		"b": {Status: "pass", Tests: map[string]string{"TestB": "pass"}},
	}))
	if out, code := gate("baseline", tree, "--results", dir); code != 0 || strings.TrimSpace(out) != base {
		t.Errorf("there: exit %d, want 0 and %s:\n%s", code, base, out)
	}
	put(other+".json", results(tree, map[string]*pkgResult{}))
	if out, code := gate("baseline", other, "--results", dir); code != 2 {
		t.Errorf("control, a file naming another tree: exit %d:\n%s", code, out)
	}
	write(t, dir, strings.Repeat("3", 40)+".json", "{not json")
	if out, code := gate("baseline", strings.Repeat("3", 40), "--results", dir); code != 2 {
		t.Errorf("control, unreadable: exit %d:\n%s", code, out)
	}
	if out, code := gate("baseline", "abcdef1", "--results", dir); code != 2 {
		t.Errorf("control, a prefix: exit %d:\n%s", code, out)
	}

	head := put("head.json", results(other, map[string]*pkgResult{
		"a": {Status: "fail", Tests: map[string]string{"TestA": "fail", "TestOld": "fail", "TestNew": "fail"}},
		"b": {Status: "fail", Tests: map[string]string{"TestB": "pass"}},
		"c": {Status: "pass", Tests: map[string]string{"TestC": "pass"}},
	}))
	out, code := gate("compare", base, head)
	for _, want := range []string{"red on head, pass on base: a TestA", "red on head, not there on base: a TestNew", "red on head, pass on base: b, with no test red"} {
		if !strings.Contains(out, want) {
			t.Errorf("compare did not say %q:\n%s", want, out)
		}
	}
	if code != 1 || strings.Contains(out, "TestOld") || strings.Contains(out, ": c") {
		t.Errorf("compare: exit %d, want 1, and nothing of base's own red or a green package:\n%s", code, out)
	}
	if out, code := gate("compare", base, base); code != 0 || strings.Contains(out, "red on head") || !strings.Contains(out, "compare by name") {
		t.Errorf("control, a head red only where base is: exit %d:\n%s", code, out)
	}
	if out, code := gate("compare", base, filepath.Join(dir, "missing.json")); code != 2 {
		t.Errorf("control, unreadable head: exit %d:\n%s", code, out)
	}
}

// A test red on base is known on head only with the same
// failure. A subtest that newly fails, or the same test failing with another text, is the
// head's, and a temporary path, a duration or a line number that moved is the same failure. A
// format 1 baseline holds no text, so its compare is by name and says so.
//
// What it costs when this fails: a test red on main hides every new failure inside it, as
// TestCommandParity hid a golden's drift from the Linux box; or every known red reads as
// new on each run, since its temporary folder differs.
func TestACompareKeysARedOnItsSubtestAndItsFailureText(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	tree, other := strings.Repeat("4", 40), strings.Repeat("5", 40)
	// ran builds the results of a run from go test -json's events: each test's lines, then its end.
	runs := 0
	ran := func(tree string, tests ...[2]string) string {
		runs++
		rs := newResults()
		rs.Tree = tree
		for _, tt := range tests {
			name, text := tt[0], tt[1]
			rs.note(testEvent{Action: "output", Package: "m/cli", Test: name, Output: "=== RUN   " + name + "\n"})
			if text != "" {
				rs.note(testEvent{Action: "output", Package: "m/cli", Test: name, Output: text})
			}
			rs.note(testEvent{Action: "output", Package: "m/cli", Test: name, Output: "--- FAIL: " + name + " (1.52s)\n"})
			rs.note(testEvent{Action: "fail", Package: "m/cli", Test: name})
		}
		rs.note(testEvent{Action: "fail", Package: "m/cli"})
		b, err := json.Marshal(rs)
		if err != nil {
			t.Fatal(err)
		}
		return write(t, dir, "run"+strconv.Itoa(runs)+".json", string(b))
	}
	gate := func(args ...string) (string, int) {
		var b bytes.Buffer
		code := run(args, &b, &b)
		return b.String(), code
	}
	known := "    parity_test.go:40: " + filepath.Join(isolate.TempDir(t), "out") + ": golden differs, pid 4411 at 0xc000123 after 0.52s\n"
	base := ran(tree, [2]string{"TestParity", known})

	moved := "    parity_test.go:44: " + filepath.Join(isolate.TempDir(t), "out") + ": golden differs, pid 902 at 0xc00fff0 after 3m2.1s\n"
	if out, code := gate("compare", base, ran(other, [2]string{"TestParity", moved})); code != 0 || out != "" {
		t.Errorf("the same failure, only its temporary path, pid, address, time and line moved: exit %d:\n%s", code, out)
	}
	out, code := gate("compare", base, ran(other, [2]string{"TestParity", known}, [2]string{"TestParity/view", "    parity_test.go:61: view.golden drifted\n"}))
	if code != 1 || !strings.Contains(out, "red on head, not there on base: m/cli TestParity/view") || strings.Contains(out, "m/cli TestParity\n") {
		t.Errorf("a red test gains a new subtest failure: exit %d, want 1 naming the subtest alone:\n%s", code, out)
	}
	out, code = gate("compare", base, ran(other, [2]string{"TestParity", "    parity_test.go:40: view.golden drifted\n"}))
	if code != 1 || !strings.Contains(out, "red on head, red on base with another failure: m/cli TestParity") {
		t.Errorf("a red test fails with another text: exit %d, want 1:\n%s", code, out)
	}

	// a format 1 baseline, the name alone: still compared, by name, and it says so
	b1, err := json.Marshal(Results{Format: formatByName, Tree: tree, Packages: map[string]*pkgResult{
		"m/cli": {Status: "fail", Tests: map[string]string{"TestParity": "fail"}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	v1 := write(t, dir, "v1.json", string(b1))
	out, code = gate("compare", v1, ran(other, [2]string{"TestParity", "    parity_test.go:40: view.golden drifted\n"}))
	if code != 0 || !strings.Contains(out, "compare by name: "+v1+" is format 1") || strings.Contains(out, "red on head") {
		t.Errorf("a format 1 baseline, a known red by name: exit %d, want 0 and the by-name line:\n%s", code, out)
	}
	out, code = gate("compare", v1, ran(other, [2]string{"TestParity", known}, [2]string{"TestOther", "x\n"}))
	if code != 1 || !strings.Contains(out, "red on head, not there on base: m/cli TestOther") {
		t.Errorf("a format 1 baseline, a new red: exit %d, want 1:\n%s", code, out)
	}
}

// TestAFailureKeepsItsDigestAcrossTheRunsTmpdirAndVersion: the same failure on base and head,
// run by seats whose TMPDIR sits outside the system's temporary folders and whose builds no tag reaches,
// keeps one digest, while a real change in its text still moves it.
func TestAFailureKeepsItsDigestAcrossTheRunsTmpdirAndVersion(t *testing.T) {
	t.Parallel()
	const one, two = "/home/someone/scratch/one", "/home/someone/scratch/two/"
	say := func(tmp, stamp, what string) string {
		return "    repo_test.go:12: skein " + stamp + ": " + tmp + "/TestRepo3141/001/out: " + what + "\n"
	}
	base := failDigest(say(one, "v0.0.0-e799fc75", "golden differs"), one, "")

	if head := failDigest(say(strings.TrimSuffix(two, "/"), "v0.0.0-e799fc75", "golden differs"), two, ""); head != base {
		t.Errorf("only the run's TMPDIR moved: digest %s on head, %s on base", head, base)
	}
	if head := failDigest(say(one, "v0.0.0-0123456789abcdef0123456789abcdef01234567", "golden differs"), one, ""); head != base {
		t.Errorf("only the untagged build's version moved: digest %s on head, %s on base", head, base)
	}
	if head := failDigest(say(one, "v0.0.0-e799fc75", "golden missing"), one, ""); head == base {
		t.Errorf("the failure's own words moved and the digest did not: %s", head)
	}
	if head := failDigest(say(one, "v0.2.3", "golden differs"), one, ""); head == base {
		t.Errorf("a tagged version is the failure's own text, not a stamp: digest %s on both", head)
	}
}

// TestAFailureKeepsItsDigestAcrossTheSystemsTempFolders: a path below one of the system's own
// temporary folders is no part of a failure, as go-files names them and with no TMPDIR given,
// alone or at the end of a longer word; a path anywhere else is the failure's own.
//
// What it costs when this fails: a test red on main reads as the drain's own red, since each run
// names another temporary folder.
func TestAFailureKeepsItsDigestAcrossTheSystemsTempFolders(t *testing.T) {
	t.Parallel()
	in := func(dir string) string {
		out := filepath.Join(dir, "out")
		return "    repo_test.go:12: " + out + ": ran with --dir=" + out + ":" + out + ":40: no golden\n"
	}
	one, two := isolate.TempDir(t), isolate.TempDir(t)
	if base, head := failDigest(in(one), "", ""), failDigest(in(two), "", ""); head != base {
		t.Errorf("only the temporary folder moved: %q on head, %q on base", failText(in(two), "", ""), failText(in(one), "", ""))
	}
	if got := failText(in(one), "", ""); got != "    repo_test.go: <tmp>: ran with --dir=<tmp>:<tmp>:40: no golden\n" {
		t.Errorf("the text round the folders: %q", got)
	}
	if failDigest(in("/home/someone/one"), "", "") == failDigest(in("/home/someone/two"), "", "") {
		t.Error("two folders that are not temporary read as one")
	}
}

// TestAFailureKeepsItsDigestAcrossTheClonesRoot: the same panic on base and head, run from
// clones in two folders, keeps one digest though its trace names each file by its absolute path,
// while a change to the path below the root still moves it.
func TestAFailureKeepsItsDigestAcrossTheClonesRoot(t *testing.T) {
	t.Parallel()
	const one, two, tmp = "/home/someone/agents/hub", "/Users/someone/clones/skein/", "/home/someone/tmp"
	panicAt := func(root, file string) string {
		return "panic: boom\n\ngoroutine 7 [running]:\nexample.com/acme/internal/cli.Run()\n\t" +
			root + "/internal/cli/" + file + ":40 +0x1c\n"
	}
	base := failDigest(panicAt(one, "run.go"), tmp, one)
	if head := failDigest(panicAt(strings.TrimSuffix(two, "/"), "run.go"), tmp, two); head != base {
		t.Errorf("only the clone's root moved: digest %s on head, %s on base", head, base)
	}
	if head := failDigest(panicAt(one, "stop.go"), tmp, one); head == base {
		t.Errorf("the failing file moved and the digest did not: %s", head)
	}
}

// A package whose cached result is not its uncached one is named, and only that one.
func TestDiffersNamesAPackageWhoseCachedResultIsNotItsUncachedOne(t *testing.T) {
	t.Parallel()
	dir, tree := t.TempDir(), strings.Repeat("1", 40)
	put := func(name, status string) string {
		b, err := json.Marshal(Results{Format: formatByText, Tree: tree, Packages: map[string]*pkgResult{
			"a": {Status: "pass", Tests: map[string]string{"TestA": "pass"}},
			"b": {Status: status, Tests: map[string]string{"TestB": status}},
		}})
		if err != nil {
			t.Fatal(err)
		}
		write(t, dir, name, string(b))
		return filepath.Join(dir, name)
	}
	cached, fresh := put("cached.json", "pass"), put("fresh.json", "fail")
	var b bytes.Buffer
	if code := run([]string{"differs", cached, fresh}, &b, &b); code != 1 || !strings.Contains(b.String(), "differs: b:") || strings.Contains(b.String(), "differs: a:") {
		t.Errorf("differs: exit %d, want 1 naming b alone:\n%s", code, b.String())
	}
	b.Reset()
	if code := run([]string{"differs", cached, cached}, &b, &b); code != 0 || b.String() != "" {
		t.Errorf("control, the same results: exit %d:\n%s", code, b.String())
	}
}
