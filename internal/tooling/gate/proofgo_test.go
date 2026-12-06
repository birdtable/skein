package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/runlog"
)

// Test (#3845 and #3846, carried from scripts/check-linux's recipe): a Go proof that passed
// on a clean tree prints the run log line skein proven reads, each tier's seconds and the
// load key=value to its end, go's the slowest of the go tier judged against main's (#3839) and
// the linked-TMPDIR run; at a release (RELEASE=1) it ends with the long fuzz's seconds,
// fuzz-long=. Its members' runs are planted, so the test runs none of them; the controls
// are a red tier and a dirty tree, which print no line.
//
// What it costs when this fails: the box's proof line loses the times runlog's ReadTimes
// reads, a release ships with no long fuzz in its proof, or a red tier's tree reads proven.
func TestTheGoProofPrintsItsTimedLineOnAGreenCleanTree(t *testing.T) {
	t.Parallel()
	ids := strings.Fields("go-proof linked-tmp race accept lint fuzz fuzz-long")
	tree := `tree [0-9a-f]{40}: go=\d+ race=\d+ accept=\d+ lint=\d+ fuzz=\d+ load=\S+`
	for _, c := range []struct {
		name, red, dirt string
		vars            []string
		want            string
	}{
		{"a drain's proof", "", "", nil, `— ` + tree + `$`},
		{"a release's proof", "", "", []string{"RELEASE=1"}, `— ` + tree + ` fuzz-long=\d+$`},
		{"the control: a red tier", "race", "", nil, ""},
		{"the control: a dirty tree", "", "internal/a/a.go", nil, ""},
	} {
		files, members := map[string]string{
			".gitignore":      "/out/\n/gate-helper\n",
			"internal/a/a.go": "package a\n",
		}, ""
		start := strconv.FormatInt(time.Now().Unix()-20, 10) + "\n"
		for _, id := range ids {
			files["out/"+id+".start"] = start
			files["out/"+id+".rc"] = "0\n"
			members += member(id, "on-demand", 1, "")
		}
		if c.red != "" {
			files["out/"+c.red+".rc"] = "1\n"
		}
		p := newPlant(t, spec{files: files, members: members, edit: func(s string) string {
			i := strings.Index(s, "  proof-go:\n")
			j := strings.Index(s[i:], "      - task: run\n")
			k := strings.Index(s[i+j:], "      - >-\n")
			if i < 0 || j < 0 || k < 0 {
				t.Fatal("the Taskfile's proof-go has no run of its members before its line")
			}
			return s[:i+j] + s[i+j+k:]
		}})
		p.git(t, "init", "-q", "-b", "main")
		p.git(t, "add", "-A")
		p.git(t, "commit", "-q", "-m", "main")
		if c.dirt != "" {
			if err := os.WriteFile(filepath.Join(p.dir, filepath.FromSlash(c.dirt)), []byte("package a // changed\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		out, code := p.run(t, nil, "proof-go", c.vars...)
		var line string
		for l := range strings.Lines(out) {
			if _, rest, ok := strings.Cut(l, "E2E (<agent>): proven <ticket> at "); ok {
				line = strings.TrimSpace(rest)
			}
		}
		switch {
		case c.want == "" && (code == 0 || line != ""):
			t.Errorf("%s: exit %d and line %q, want a refusal and no line\n%s", c.name, code, line, out)
		case c.want != "" && (code != 0 || !regexp.MustCompile(`^[0-9a-f]+ `+c.want).MatchString(line)):
			t.Errorf("%s: exit %d, line %q, want %s\n%s", c.name, code, line, c.want, out)
		case c.want != "":
			roundTrip(t, c.name, "E2E (box): proven acme#1 at "+line, gitIn(t, p.dir, "rev-parse", "HEAD^{tree}"))
		}
	}
}

// roundTrip holds a proof line, as the run log holds it once its agent and ticket are
// written in, to what skein proven reads (carried from main's TestCheckLinuxRecipe): a
// verdict, the proof of tree, the five tiers named in their order, and their seconds and
// the load as ReadTimes reads them.
func roundTrip(t *testing.T, name, line, tree string) {
	t.Helper()
	v, ok := runlog.ParseVerdict(line)
	if !ok {
		t.Errorf("%s: runlog does not read %q as a verdict", name, line)
		return
	}
	if got, ok := runlog.ProvenTree([]runlog.Verdict{v}, tree); !ok || got.Subject != "acme#1" {
		t.Errorf("%s: runlog does not take %q as the proof of tree %s", name, line, tree)
	}
	order := -1
	for _, tier := range []string{"go", "race", "accept", "lint", "fuzz"} {
		i := strings.Index(v.Note, " "+tier+"=")
		if i <= order {
			t.Errorf("%s: the note %q does not name %s after the tier before it", name, v.Note, tier)
		}
		order = i
	}
	// a load the run could not read is "unread", never 0 (R5), and reads as no load
	if got, ok := runlog.ReadTimes(v.Note); !ok || len(got.Seconds) < 5 || got.LoadRead == strings.Contains(v.Note, "load=unread") {
		t.Errorf("%s: runlog does not read five tiers' seconds and the load from %q: %+v", name, v.Note, got)
	}
}
