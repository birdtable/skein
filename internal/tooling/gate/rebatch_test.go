package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The batch v9.9.9's plants carry: its heading, the opening a person wrote,
// and the first batch's line, as changie writes a version file (no newline at
// its end).
const firstBatch = "## v9.9.9 (6 December 2026)\n\nUpgrade with care: the opening a person wrote.\n\n- **One.** The first batch's line."

// A change file that came after the batch, and its line.
const (
	lateFile = "body: '- **Two.** A fix that landed after the batch.'\ntime: 2026-12-06T01:00:00Z\n"
	lateLine = "- **Two.** A fix that landed after the batch."
)

// Test (#3841, LC-5): change files that came after a release's batch go into
// the batch on the release's last drain, with no files restored by hand: the
// release takes changie's lines for them and puts them after the batch's last
// line, keeping its heading and the opening a person wrote, merges
// CHANGELOG.md again, clears .changes/none and stops, saying to commit it;
// run again on the committed drain, it says the drain carries the entry. On
// main the same files refuse the release, naming each, and tag nothing: the
// tag's tree would leave them out of its notes. A drain whose batch file is
// missing refuses and removes nothing. changie is the pinned one, run in the
// plant.
//
// What it costs when this fails: a fix that lands on the release drain after
// its batch is left out of the release's notes and tagged anyway, or the
// re-batch is the night's manual restore of fifty change files again (26b).
func TestAReleaseDrainMergesChangeFilesThatCameAfterItsBatch(t *testing.T) {
	t.Parallel()
	const drain = "drain-2026-12-06-26b"
	planted := func(t *testing.T, files map[string]string) plant {
		t.Helper()
		tree := map[string]string{
			".changie.yaml":              read(t, ".changie.yaml"),
			".changes/header.tpl.md":     "# What changed\n",
			".changes/v9.9.9.md":         firstBatch,
			".changes/unreleased/b.yaml": lateFile,
			".changes/none/4300.md":      "Nothing a person running skein would notice.\n",
			"CHANGELOG.md":               "# What changed\n\n" + firstBatch + "\n",
		}
		for k, v := range files {
			if v == "" {
				delete(tree, k)
				continue
			}
			tree[k] = v
		}
		p := newPlant(t, spec{
			files: tree,
			edit: func(s string) string {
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
		return p
	}
	release := func(t *testing.T, p plant) (string, int) {
		t.Helper()
		out, code := p.run(t, pushEnv(skeinSays(t, true)), "release", "VERSION=v9.9.9")
		if strings.Contains(out, "parity ran") || strings.Contains(out, "release-mac ran") || strings.TrimSpace(gitIn(t, p.dir, "tag", "--list")) != "" {
			t.Errorf("a release that stops ran its tiers or made a tag\n%s", out)
		}
		return out, code
	}
	there := func(p plant, name string) bool { _, err := os.Stat(filepath.Join(p.dir, name)); return err == nil }

	t.Run("on the drain the files go into the batch", func(t *testing.T) {
		t.Parallel()
		p := planted(t, nil)
		gitIn(t, p.dir, "switch", "-q", "-c", drain)
		out, code := release(t, p)
		if code == 0 || !strings.Contains(out, drain+" carries v9.9.9's entry and change files that came after it: merged them into .changes/v9.9.9.md") {
			t.Errorf("exit %d, want a stop saying the files were merged into the batch\n%s", code, out)
		}
		if got, want := textOf(t, filepath.Join(p.dir, ".changes", "v9.9.9.md")), firstBatch+"\n"+lateLine; got != want {
			t.Errorf(".changes/v9.9.9.md is\n%s\nwant the batch as it was and the late line after it\n%s", got, want)
		}
		log := textOf(t, filepath.Join(p.dir, "CHANGELOG.md"))
		for _, w := range []string{"Upgrade with care", "**One.**", "**Two.**"} {
			if !strings.Contains(log, w) {
				t.Errorf("CHANGELOG.md, merged again, leaves out %q:\n%s", w, log)
			}
		}
		if there(p, ".changes/unreleased/b.yaml") || there(p, ".changes/none/4300.md") {
			t.Errorf("the merged change file or the none marker is still there\n%s", out)
		}
		// committed as the drain's last commit, the drain carries the entry
		commitAll(t, p.dir, "the batch again")
		// and runs the full parity there (#3842), still with no tier and no tag
		out, code = p.run(t, pushEnv(skeinSays(t, true)), "release", "VERSION=v9.9.9")
		if code != 0 || !strings.Contains(out, drain+" carries v9.9.9's entry. Merge nothing onto it after") ||
			!strings.Contains(out, "parity ran") || strings.Contains(out, "release-mac ran") ||
			strings.TrimSpace(gitIn(t, p.dir, "tag", "--list")) != "" {
			t.Errorf("the committed drain: exit %d, want 0, the parity alone, and saying it carries the entry\n%s", code, out)
		}
	})
	t.Run("on main the files refuse the tag, named", func(t *testing.T) {
		t.Parallel()
		p := planted(t, nil)
		out, code := release(t, p)
		if code == 0 || !strings.Contains(out, "change files that came after its batch, which its notes leave out: .changes/unreleased/b.yaml") ||
			!strings.Contains(out, "nothing is tagged") {
			t.Errorf("exit %d, want a refusal naming .changes/unreleased/b.yaml\n%s", code, out)
		}
		if !there(p, ".changes/unreleased/b.yaml") || textOf(t, filepath.Join(p.dir, ".changes", "v9.9.9.md")) != firstBatch {
			t.Errorf("the refusal on main changed the batch or its files\n%s", out)
		}
	})
	t.Run("a drain with no batch file refuses and removes nothing", func(t *testing.T) {
		t.Parallel()
		p := planted(t, map[string]string{".changes/v9.9.9.md": ""})
		gitIn(t, p.dir, "switch", "-q", "-c", drain)
		out, code := release(t, p)
		if code == 0 || !strings.Contains(out, "could not be merged into it") || !there(p, ".changes/unreleased/b.yaml") {
			t.Errorf("exit %d, want a refusal that leaves the change file\n%s", code, out)
		}
	})
}

// Test (#3841): rebatch puts changie's lines after the batch's last line, a
// line after a list and a blank line after a paragraph, keeps the heading and
// the opening, and removes the files it was named. It refuses, removing
// nothing, a file not under .changes/unreleased, a batch that is not the
// version's heading and lines, and a version with no batch file.
//
// What it costs when this fails: the re-batch writes over the opening a person
// wrote, joins the new lines to its last paragraph, or removes a file that is
// not a change file.
func TestRebatchKeepsTheBatchAndAddsTheLateLines(t *testing.T) {
	t.Parallel()
	late := "## v9.9.9 (7 December 2026)\n\n" + lateLine
	for _, c := range []struct {
		name, batch, in string
		files           []string
		want            string // the batch file after, or "" for a refusal
		says            string
	}{
		{name: "after a list", batch: firstBatch, in: late, files: []string{".changes/unreleased/b.yaml"},
			want: firstBatch + "\n" + lateLine, says: "merged 1 change files"},
		{name: "after a paragraph", batch: "## v9.9.9 (6 December 2026)\n\nOnly an opening.\n", in: late, files: []string{".changes/unreleased/b.yaml"},
			want: "## v9.9.9 (6 December 2026)\n\nOnly an opening.\n\n" + lateLine},
		{name: "a file outside unreleased", batch: firstBatch, in: late, files: []string{".changes/none/4300.md"},
			says: "is not a change file under .changes/unreleased"},
		{name: "another version's batch", batch: firstBatch, in: "## v9.9.8 (7 December 2026)\n\n" + lateLine, files: []string{".changes/unreleased/b.yaml"},
			says: "is not v9.9.9's heading and its lines"},
		{name: "no batch file", in: late, files: []string{".changes/unreleased/b.yaml"}, says: "so there is no batch to merge into"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			write(t, dir, ".changes/unreleased/b.yaml", lateFile)
			write(t, dir, ".changes/none/4300.md", "a reason\n")
			if c.batch != "" {
				write(t, dir, ".changes/v9.9.9.md", c.batch)
			}
			var o, e bytes.Buffer
			code := rebatch(dir, "v9.9.9", strings.NewReader(c.in), c.files, &lines{w: &o}, &lines{w: &e})
			if (code == 0) != (c.want != "") || !strings.Contains(o.String()+e.String(), c.says) {
				t.Fatalf("exit %d, want ok %v saying %q\n%s%s", code, c.want != "", c.says, o.String(), e.String())
			}
			if got := textOf(t, filepath.Join(dir, ".changes", "v9.9.9.md")); c.want != "" && got != c.want {
				t.Errorf("the batch is\n%q\nwant\n%q", got, c.want)
			} else if c.want == "" && got != c.batch {
				t.Errorf("a refusal changed the batch to %q", got)
			}
			if _, err := os.Stat(filepath.Join(dir, ".changes", "unreleased", "b.yaml")); (err == nil) == (c.want != "") {
				t.Errorf("the change file: %v, want removed only when merged", err)
			}
			if _, err := os.Stat(filepath.Join(dir, ".changes", "none", "4300.md")); err != nil {
				t.Errorf("rebatch removed the none marker, which is clear-none's: %v", err)
			}
		})
	}
	// release-state names each waiting file after the word, and says entry with none
	dir := t.TempDir()
	write(t, dir, "CHANGELOG.md", "# What changed\n\n"+firstBatch+"\n")
	write(t, dir, ".changes/unreleased/a.yaml", lateFile)
	write(t, dir, ".changes/unreleased/b.yaml", lateFile)
	var o bytes.Buffer
	if code := releaseState(dir, "v9.9.9", &lines{w: &o}, &lines{w: io.Discard}); code != 0 || o.String() != "rebatch .changes/unreleased/a.yaml .changes/unreleased/b.yaml\n" {
		t.Errorf("release-state with late files: exit %d, %q", code, o.String())
	}
	for _, f := range []string{"a.yaml", "b.yaml"} {
		if err := os.Remove(filepath.Join(dir, ".changes", "unreleased", f)); err != nil {
			t.Fatal(err)
		}
	}
	o.Reset()
	if code := releaseState(dir, "v9.9.9", &lines{w: &o}, &lines{w: io.Discard}); code != 0 || o.String() != "entry\n" {
		t.Errorf("release-state with none waiting: exit %d, %q, want entry", code, o.String())
	}
	// a release candidate's batch keeps the change files, so its entry with one waiting is entry
	write(t, dir, "CHANGELOG.md", "# What changed\n\n## v9.9.9-rc.1 (4 December 2026)\n\n- One.\n")
	write(t, dir, ".changes/unreleased/a.yaml", lateFile)
	o.Reset()
	if code := releaseState(dir, "v9.9.9-rc.1", &lines{w: &o}, &lines{w: io.Discard}); code != 0 || o.String() != "entry\n" {
		t.Errorf("release-state of a release candidate with its change files kept: exit %d, %q, want entry", code, o.String())
	}
	o.Reset()
	if code := releaseState(dir, "v9.9.9", &lines{w: &o}, &lines{w: io.Discard}); code != 0 || o.String() != "batch\n" {
		t.Errorf("release-state of the release after its candidate: exit %d, %q, want batch", code, o.String())
	}
}
