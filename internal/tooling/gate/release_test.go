package main

import (
	"bytes"
	"cmp"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// releaseParity is the release task's run of the full parity, which a plant stands in for.
const releaseParity = "{{.CHILD}} run {{.PASS}} IDS=parity-stamp && PARITY_STEPS= SKEIN_WORKERS=$w {{.CHILD}} run {{.PASS}} IDS=parity"

// releasePlant is a plant whose Taskfile runs release-mac as a line that says
// it ran, with GOPROVEN when it was given, and whose main holds v9.9.9's
// CHANGELOG entry and is pushed to an origin of its own.
func releasePlant(t *testing.T, changelog string) plant {
	t.Helper()
	p := newPlant(t, spec{
		files: map[string]string{"CHANGELOG.md": changelog, ".changes/unreleased/.keep": ""},
		edit: func(s string) string {
			s = strings.Replace(s, releaseParity, `echo "parity ran"`, 1)
			return strings.Replace(s, "{{.CHILD}} release-mac {{.PASS}} PARITY_DONE=1 ${g:+GOPROVEN=1}", `echo "release-mac ran${g:+ GOPROVEN=1}"`, 1)
		},
	})
	commitAll(t, p.dir, "the plant")
	identify(t, p.dir)
	origin := t.TempDir()
	gitIn(t, origin, "init", "-q", "--bare")
	gitIn(t, p.dir, "remote", "add", "origin", origin)
	gitIn(t, p.dir, "push", "-q", "origin", "main")
	gitIn(t, p.dir, "fetch", "-q", "origin")
	return p
}

// identify gives a plant repo a committer of its own: the release tags with git tag -a, which
// needs one, and the plant's HOME has no git config. macOS makes one up from the host's name,
// and Linux refuses ("Committer identity unknown"), so without it the tag fails on Linux alone.
func identify(t *testing.T, dir string) {
	t.Helper()
	gitIn(t, dir, "config", "user.name", "a")
	gitIn(t, dir, "config", "user.email", "a@example.com")
}

// skeinSays is a fake skein whose proven names every tree, or none.
func skeinSays(t *testing.T, proven bool) string {
	t.Helper()
	body := "#!/bin/sh\nexit 1\n"
	if proven {
		body = "#!/bin/sh\n[ \"$1\" = proven ] && echo \"E2E (box): proven acme#1 at abcdef1, note: go=1 fuzz=1 load=1 fuzz-long=9\" && exit 0\nexit 1\n"
	}
	return program(t, t.TempDir(), "skein", body)
}

// Test 29 (#3450 B2, #3457, #888): the release task tags main after the Mac's
// tiers, never pushing. It takes the Linux box's proof of the tree's Go tiers,
// SKEIN_GO_PROVEN or a verdict skein proven reads, and runs release-mac with
// GOPROVEN, so the members that proof stands for skip; with none it runs them
// all. A proof of another tree, an abbreviated one among them, refuses, naming
// both, and tags nothing. A branch that is not main refuses, and so does a
// detached HEAD that is not origin/main's commit; one that is, as e2e stands
// in a fleet's shared clone (#453, B-619), tags.
//
// What it costs when this fails: a release on a box's proof runs every Go tier
// again on the Mac, or a release is tagged on a proof of the tree before, or
// from a commit that is not main.
func TestReleaseTakesTheLinuxProofOfTheGoTiers(t *testing.T) {
	t.Parallel()
	entry := "# Changelog\n\n## v9.9.9 (1 November 2026)\n\nWords.\n"
	tree := func(p plant) string { return strings.TrimSpace(gitIn(t, p.dir, "rev-parse", "HEAD^{tree}")) }
	tags := func(p plant) string { return strings.TrimSpace(gitIn(t, p.dir, "tag", "--list")) }
	// a proof line of a tree no Linux machine ran the long fuzz on
	const noLongFuzz = "#!/bin/sh\necho \"E2E (mac): proven acme#1 at abcdef1, note: go=1 fuzz=1 load=1\"\n"
	cases := []struct {
		name   string
		proven bool
		bin    string
		env    func(tree string) []string
		before func(p plant)
		tagged bool
		says   func(tree string) []string
	}{
		{name: "SKEIN_GO_PROVEN of this tree runs the Mac's part alone",
			env:    func(tr string) []string { return []string{"SKEIN_GO_PROVEN=" + tr} },
			tagged: true, says: func(tr string) []string {
				return []string{"proven on Linux at tree " + tr, "release-mac ran GOPROVEN=1", "tagged v9.9.9"}
			}},
		{name: "a verdict skein proven reads runs the Mac's part alone", proven: true,
			tagged: true, says: func(string) []string {
				return []string{"skein proven: E2E (box): proven acme#1", "release-mac ran GOPROVEN=1"}
			}},
		{name: "a proof line without fuzz-long refuses, naming it",
			before: func(p plant) {},
			bin:    noLongFuzz,
			says:   func(string) []string { return []string{"has no fuzz-long=<s>", "nothing is tagged"} }},
		{name: "a proof line without fuzz-long is taken with the deferral, and says so",
			bin:    noLongFuzz,
			env:    func(string) []string { return []string{"SKEIN_FUZZ_LONG_DEFERRED=3574"} },
			tagged: true, says: func(string) []string {
				return []string{"the long fuzz did not run for this tag", "release-mac ran GOPROVEN=1"}
			}},
		{name: "another value of the deferral refuses, as none does",
			bin:  noLongFuzz,
			env:  func(string) []string { return []string{"SKEIN_FUZZ_LONG_DEFERRED=1"} },
			says: func(string) []string { return []string{"has no fuzz-long=<s>", "nothing is tagged"} }},
		{name: "the control: no proof runs every tier",
			tagged: true, says: func(string) []string { return []string{"so this machine runs them", "release-mac ran\n"} }},
		{name: "a proof of another tree refuses, naming both", proven: true,
			env:  func(string) []string { return []string{"SKEIN_GO_PROVEN=" + strings.Repeat("a", 40)} },
			says: func(tr string) []string { return []string{strings.Repeat("a", 40), tr, "nothing is tagged"} }},
		{name: "an abbreviated tree is another tree",
			env:  func(tr string) []string { return []string{"SKEIN_GO_PROVEN=" + tr[:12]} },
			says: func(string) []string { return []string{"that proof is for another tree"} }},
		{name: "a branch that is not main refuses",
			before: func(p plant) { gitIn(t, p.dir, "switch", "-q", "-c", "topic") },
			says:   func(string) []string { return []string{"this is the branch topic"} }},
		{name: "a detached HEAD at origin/main tags",
			before: func(p plant) { gitIn(t, p.dir, "switch", "-q", "--detach", "main") },
			tagged: true, says: func(string) []string { return []string{"tagged v9.9.9"} }},
		{name: "a detached HEAD past origin/main refuses",
			before: func(p plant) {
				gitIn(t, p.dir, "switch", "-q", "--detach", "main")
				gitIn(t, p.dir, "commit", "-q", "--allow-empty", "-m", "past main")
			},
			says: func(string) []string { return []string{"while origin/main is"} }},
		// carried from main's TestTheReleaseRunsFromADetachedHeadAtOriginMain
		{name: "a dirty detached HEAD at origin/main refuses",
			before: func(p plant) {
				gitIn(t, p.dir, "switch", "-q", "--detach", "main")
				if err := os.WriteFile(filepath.Join(p.dir, ".changes", "unreleased", ".keep"), []byte("changed\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			},
			says: func(string) []string { return []string{"main has changes not committed"} }},
		{name: "a detached HEAD with no origin to read refuses",
			before: func(p plant) {
				gitIn(t, p.dir, "switch", "-q", "--detach", "main")
				gitIn(t, p.dir, "remote", "remove", "origin")
			},
			says: func(string) []string { return []string{"can't be shown to be main's commit"} }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			p := releasePlant(t, entry)
			if c.before != nil {
				c.before(p)
			}
			bin := skeinSays(t, c.proven)
			if c.bin != "" {
				bin = program(t, t.TempDir(), "skein", c.bin)
			}
			env := pushEnv(bin)
			if c.env != nil {
				env = append(env, c.env(tree(p))...)
			}
			out, code := p.run(t, env, "release", "VERSION=v9.9.9")
			if (code == 0) != c.tagged || (tags(p) == "v9.9.9") != c.tagged {
				t.Errorf("exit %d, tags %q, want tagged %v\n%s", code, tags(p), c.tagged, out)
			}
			for _, w := range c.says(tree(p)) {
				if !strings.Contains(out, w) {
					t.Errorf("the release does not say %q\n%s", w, out)
				}
			}
			if c.tagged && !strings.Contains(out, "not pushed") {
				t.Errorf("a tag is made and said not pushed\n%s", out)
			}
			if c.tagged && !strings.Contains(out, "start release.yml, module.yml and go-live.yml with the tag v9.9.9") {
				t.Errorf("a tag is made and the workflows to start by hand are not named\n%s", out)
			}
			// a tag is annotated, on the commit the release ran at
			if c.tagged {
				if kind, on, head := gitIn(t, p.dir, "cat-file", "-t", "v9.9.9"), gitIn(t, p.dir, "rev-parse", "v9.9.9^{commit}"), gitIn(t, p.dir, "rev-parse", "HEAD"); kind != "tag" || on != head {
					t.Errorf("the tag is a %s on %s, want an annotated one on HEAD %s", kind, on, head)
				}
			}
		})
	}
}

// Test 30 (#3450 B2, #3457): with no CHANGELOG entry for the version, the
// release task says how to write a change file when there is none, and tags
// nothing; a version that is not vX.Y.Z refuses before anything is read.
//
// What it costs when this fails: a release is tagged with no notes, or a tag
// named v1.2 that the workflow's guard then refuses after the Mac's tiers ran.
func TestAReleaseWithNoEntryStopsBeforeItsTiers(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, version, says string }{
		{"no entry and no change file", "v9.9.9", "no change file under .changes/unreleased for v9.9.9"},
		{"a version that is not vX.Y.Z", "v9.9", "v9.9 is not vX.Y.Z"},
		{"a pre-release that is not a release candidate", "v9.9.9-beta.1", "v9.9.9-beta.1 is not vX.Y.Z or vX.Y.Z-rc.N"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			p := releasePlant(t, "# Changelog\n")
			out, code := p.run(t, pushEnv(skeinSays(t, true)), "release", "VERSION="+c.version)
			if code == 0 || !strings.Contains(out, c.says) || strings.Contains(out, "release-mac ran") {
				t.Errorf("exit %d, want a refusal saying %q before the tiers\n%s", code, c.says, out)
			}
		})
	}
}

// Test 33 (#3841, LC-5, carried from #3909): a drain-* branch is the
// release's last drain. Without the version's entry, the release batches the
// change files there and stops, saying to commit the batch as the drain's last
// commit; with it and no change file waiting, the release says the drain
// carries the entry and to tag on main once it lands, and runs no tier (files
// that came after the batch are TestAReleaseDrainMergesChangeFilesThatCameAfterItsBatch's). A drain never tags, and a drain with
// changes not committed refuses. The control: on main the batch also stops,
// and says a batch on main is a tree no drain proved.
//
// What it costs when this fails: the changelog batch lands after the drain's
// proof, so the tag's tree is one no Linux box proved and the Go tiers run
// again, or a release is tagged on a drain that never landed.
func TestAReleaseDrainBatchesAndTagsNothing(t *testing.T) {
	t.Parallel()
	const drain = "drain-2026-12-04-9"
	batched := func(t *testing.T, entry string, before func(p plant)) plant {
		t.Helper()
		p := newPlant(t, spec{
			files: map[string]string{"CHANGELOG.md": entry, ".changes/unreleased/a.yaml": "body: Words.\n"},
			edit: func(s string) string {
				s = strings.ReplaceAll(s, `{{.CHANGIE}} batch "$v" $keep && {{.CHANGIE}} merge`, `echo "## $v (batched $keep)" >> CHANGELOG.md`)
				s = strings.Replace(s, releaseParity, `echo "parity ran"`, 1)
				s = strings.Replace(s, releaseParity, `echo "parity ran"`, 1)
				return strings.Replace(s, "{{.CHILD}} release-mac {{.PASS}} PARITY_DONE=1 ${g:+GOPROVEN=1}", `echo "release-mac ran"`, 1)
			},
		})
		commitAll(t, p.dir, "the plant")
		identify(t, p.dir)
		origin := t.TempDir()
		gitIn(t, origin, "init", "-q", "--bare")
		gitIn(t, p.dir, "remote", "add", "origin", origin)
		gitIn(t, p.dir, "push", "-q", "origin", "main")
		gitIn(t, p.dir, "fetch", "-q", "origin")
		if before != nil {
			before(p)
		}
		return p
	}
	onDrain := func(p plant) { gitIn(t, p.dir, "switch", "-q", "-c", drain) }
	for _, c := range []struct {
		name    string
		version string
		entry   string
		before  func(p plant)
		ok      bool
		says    string
		batch   string
	}{
		{name: "a drain without the entry batches and stops", entry: "# Changelog\n", before: onDrain,
			says: "commit it as the drain's last commit; then push the drain: its pull request's hosted test.yml run is the proof of the tag's tree", batch: "## v9.9.9 (batched --remove-prereleases)"},
		// a release candidate's batch keeps the change files for the release's own batch, and
		// its entry with them waiting is its entry, not a batch to merge them into
		{name: "a release candidate's batch keeps the change files", version: "v9.9.9-rc.1", entry: "# Changelog\n", before: onDrain,
			says: "commit it as the drain's last commit", batch: "## v9.9.9-rc.1 (batched --keep)"},
		{name: "a release candidate's entry with change files waiting says to tag on main", version: "v9.9.9-rc.1", ok: true,
			entry: "# Changelog\n\n## v9.9.9-rc.1 (4 December 2026)\n", before: func(p plant) { onDrain(p); commitAll(t, p.dir, "the batch") },
			says: drain + " carries v9.9.9-rc.1's entry"},
		{name: "a drain with the entry says to tag on main", entry: "# Changelog\n\n## v9.9.9 (4 December 2026)\n", ok: true,
			before: func(p plant) {
				onDrain(p)
				gitIn(t, p.dir, "rm", "-q", ".changes/unreleased/a.yaml") // batched: no change file waits
				commitAll(t, p.dir, "the batch")
			},
			says: drain + " carries v9.9.9's entry. Merge nothing onto it after: its proof is the proof of the tag's tree. Push it: its pull request's hosted test.yml run is the proof of the tag's tree"},
		{name: "a drain with changes not committed refuses", entry: "# Changelog\n",
			before: func(p plant) { onDrain(p); write(t, p.dir, "loose.txt", "x\n") },
			says:   drain + " has changes not committed"},
		{name: "the control: a batch on main says no drain proved it", entry: "# Changelog\n",
			says: "a tree no drain proved", batch: "## v9.9.9 (batched --remove-prereleases)"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			p := batched(t, c.entry, c.before)
			v := cmp.Or(c.version, "v9.9.9")
			out, code := p.run(t, pushEnv(skeinSays(t, true)), "release", "VERSION="+v)
			if (code == 0) != c.ok || !strings.Contains(out, c.says) {
				t.Errorf("exit %d, want ok %v saying %q\n%s", code, c.ok, c.says, out)
			}
			if strings.Contains(out, "release-mac ran") || strings.TrimSpace(gitIn(t, p.dir, "tag", "--list")) != "" {
				t.Errorf("a release that stops ran its tiers or made a tag\n%s", out)
			}
			if log := textOf(t, filepath.Join(p.dir, "CHANGELOG.md")); strings.Contains(log, "(batched") != (c.batch != "") || !strings.Contains(log, c.batch) {
				t.Errorf("CHANGELOG.md is\n%s\nwant it batched as %q\n%s", log, c.batch, out)
			}
		})
	}
}

// Test 31 (#3450 B2, #888): the members marked proof: go skip on a release
// whose tree the Linux box proved, and every other member runs.
//
// What it costs when this fails: the Mac runs again what the box proved, or
// skips a browser member the proof never ran.
func TestTheLinuxProofSkipsOnlyTheGoTiers(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	c := cfg{out: dir, members: write(t, dir, "members.yaml", "format: 1\nmembers:\n"+
		member("race", "verify", 120, ", proof: go")+member("smoke", "verify", 90, ", page: true"))}
	var out bytes.Buffer
	if got := skip(c, "race", "darwin", push{kind: "goproven"}, &lines{w: &out}, &lines{w: io.Discard}); got != 0 || !strings.Contains(out.String(), "proved this tree's Go tiers") {
		t.Errorf("race on a proven tree: exit %d, want 0 (skip) saying why\n%s", got, out.String())
	}
	if got := skip(c, "smoke", "darwin", push{kind: "goproven"}, &lines{w: io.Discard}, &lines{w: io.Discard}); got != 1 {
		t.Errorf("smoke on a proven tree: exit %d, want 1 (run)", got)
	}
	if got := skip(c, "race", "darwin", push{kind: "full"}, &lines{w: io.Discard}, &lines{w: io.Discard}); got != 1 {
		t.Errorf("the control, race with no proof: exit %d, want 1 (run)", got)
	}
}

// Test 32 (#3450 B2): install puts the binary in place by one rename, so the
// old file is whole until the new one replaces it, and leaves nothing beside it.
//
// What it costs when this fails: a hook runs a half-written skein and the
// system kills it, or a push gate finds no skein for a moment and refuses.
func TestInstallReplacesTheBinaryInOneRename(t *testing.T) {
	t.Parallel()
	src, dir := filepath.Join(t.TempDir(), "skein"), filepath.Join(t.TempDir(), "bin")
	write(t, filepath.Dir(src), "skein", "new\n")
	write(t, dir, "skein", "old\n")
	old, err := os.Open(filepath.Join(dir, "skein"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = old.Close() }()
	var o bytes.Buffer
	if got := install(src, dir, &lines{w: &o}, &lines{w: io.Discard}); got != 0 {
		t.Fatalf("install: exit %d\n%s", got, o.String())
	}
	if b, _ := io.ReadAll(old); string(b) != "old\n" {
		t.Errorf("the file open before the install reads %q, want old: it was written over in place", b)
	}
	if got := textOf(t, filepath.Join(dir, "skein")); got != "new\n" {
		t.Errorf("the installed binary is %q, want new", got)
	}
	if fi, err := os.Stat(filepath.Join(dir, "skein")); err != nil || fi.Mode().Perm() != 0o755 {
		t.Errorf("the installed binary: %v, want mode 0755", err)
	}
	if es, _ := os.ReadDir(dir); len(es) != 1 {
		t.Errorf("install left %d files in the folder, want the binary alone", len(es))
	}
}

// Test (#3842, carried from scripts/release): a release starts the full parity as soon as its
// tree exists: it says the tree's one Linux proof and the line that runs it, then
// runs the stamp and the parity alone at RELEASE_PARITY_WORKERS (4 unless set) and says its
// time, and only then reads the proof and runs release-mac, which leaves the parity out. The
// control is a parity that fails, which tags nothing.
//
// What it costs when this fails: the release waits for the proof before its longest step and
// runs past its budget, or runs the parity twice, or beside release-mac's fan-out.
func TestAReleaseRunsTheFullParityFirstAndAlone(t *testing.T) {
	t.Parallel()
	entry := "# Changelog\n\n## v9.9.9 (1 November 2026)\n\nWords.\n"
	parity := releaseParity
	for _, c := range []struct {
		name, run string
		vars      []string
		tagged    bool
		says      []string
	}{
		{"six workers unless set", `echo "parity ran SKEIN_WORKERS=$w"`, nil, true,
			[]string{"has no Linux run", "parity ran SKEIN_WORKERS=4", "the full parity took", "so this machine runs them", "release-mac ran"}},
		{"RELEASE_PARITY_WORKERS sets the width", `echo "parity ran SKEIN_WORKERS=$w"`, []string{"RELEASE_PARITY_WORKERS=3"}, true,
			[]string{"parity ran SKEIN_WORKERS=3", "release-mac ran"}},
		{"the control: a red parity tags nothing", "false", nil, false,
			[]string{"the full parity failed, so nothing is tagged"}},
	} {
		p := newPlant(t, spec{
			files: map[string]string{"CHANGELOG.md": entry, ".changes/unreleased/.keep": ""},
			edit: func(s string) string {
				if !strings.Contains(s, parity) {
					t.Fatal("the release task runs no parity of its own")
				}
				s = strings.Replace(s, parity, c.run, 1)
				return strings.Replace(s, "{{.CHILD}} release-mac {{.PASS}} PARITY_DONE=1 ${g:+GOPROVEN=1}", `echo "release-mac ran"`, 1)
			},
		})
		commitAll(t, p.dir, "the plant")
		identify(t, p.dir)
		origin := t.TempDir()
		gitIn(t, origin, "init", "-q", "--bare")
		gitIn(t, p.dir, "remote", "add", "origin", origin)
		gitIn(t, p.dir, "push", "-q", "origin", "main")
		out, code := p.run(t, append(pushEnv(skeinSays(t, false)), c.vars...), "release", "VERSION=v9.9.9")
		tagged := strings.TrimSpace(gitIn(t, p.dir, "tag", "--list")) == "v9.9.9"
		if (code == 0) != c.tagged || tagged != c.tagged {
			t.Errorf("%s: exit %d, tagged %v, want %v\n%s", c.name, code, tagged, c.tagged, out)
		}
		at := -1
		for _, w := range c.says {
			i := strings.Index(out, w)
			if i < at {
				t.Errorf("%s: the release does not say %q after what it said before\n%s", c.name, w, out)
			}
			at = i
		}
		if !c.tagged && strings.Contains(out, "release-mac ran") {
			t.Errorf("%s: release-mac ran after a red parity\n%s", c.name, out)
		}
		if _, err := os.Stat(filepath.Join(p.dir, ".git", "skein-parity")); (err == nil) != c.tagged {
			t.Errorf("%s: a pass noted %v, want %v: only a parity that passed is", c.name, err == nil, c.tagged)
		}
	}
}

// Test (#3842): the release drain that carries the entry runs the full parity itself, beside
// the Linux proof, and the release on main does not run it again for that tree. A red parity
// is remembered for no tree, and another tree runs it again.
//
// What it costs when this fails: the release's longest step waits for the drain to land, or
// runs twice, or a tree is tagged on the parity of another.
func TestAReleaseDrainRunsTheParityOnceForItsTree(t *testing.T) {
	t.Parallel()
	p := releasePlant(t, "# Changelog\n\n## v9.9.9 (6 December 2026)\n\nWords.\n")
	run := func(want bool, says string) {
		t.Helper()
		out, code := p.run(t, pushEnv(skeinSays(t, true)), "release", "VERSION=v9.9.9")
		if code != 0 || strings.Contains(out, "parity ran") != want || !strings.Contains(out, says) {
			t.Errorf("exit %d, want the parity run %v and %q\n%s", code, want, says, out)
		}
	}
	gitIn(t, p.dir, "switch", "-q", "-c", "drain-2026-12-06-9")
	run(true, "the full parity took")
	run(false, "the full parity already passed on tree")
	gitIn(t, p.dir, "switch", "-q", "main")
	run(false, "the full parity already passed on tree")
	gitIn(t, p.dir, "tag", "-d", "v9.9.9")
	// a note that does not read as this tree's runs the parity
	tree := strings.TrimSpace(gitIn(t, p.dir, "rev-parse", "HEAD^{tree}"))
	other := "tree=" + strings.Repeat("a", 40) + " workers=6 seconds=1 at=2026-12-06T00:00:00Z\n"
	if err := os.WriteFile(filepath.Join(p.dir, ".git", "skein-parity", tree), []byte(other), 0o600); err != nil {
		t.Fatal(err)
	}
	run(true, "the full parity took")
	gitIn(t, p.dir, "tag", "-d", "v9.9.9")
	gitIn(t, p.dir, "switch", "-q", "drain-2026-12-06-9")
	if err := os.WriteFile(filepath.Join(p.dir, ".changes", "unreleased", ".keep"), []byte("another tree\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	commitAll(t, p.dir, "another tree")
	run(true, "the full parity took")
}
