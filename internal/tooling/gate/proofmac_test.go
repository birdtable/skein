package main

import (
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Test (carried from scripts/proof-mac): the Mac's half of a drain proof is one
// fan-out under one heavy-test hold, which the members inside are told they hold
// (SKEIN_HEAVY_HELD, so no member waits behind its own run), and its last line gives
// each stage, the gates, go test over every package and the race on three, its
// seconds and names a red stage, exiting 1. armed is not among its gates: it reads the clone. Its members' runs are planted, so the test runs
// none of them; the control is the same run with one gate red.
//
// What it costs when this fails: the proof takes the slot once a stage, or its line says
// red=none over a red gate and e2e's verdict proves a tree a gate failed.
func TestTheMacProofRunsEveryStepUnderOneHoldAndNamesTheRedStage(t *testing.T) {
	t.Parallel()
	ids := strings.Fields("build secrets vuln mod-verify vet-cross go-all race3")
	// The proof tests the tree, and armed reads the machine's clone, armed after the tree lands
	// (25q went red on the clone's main-style arming): it is the push tier's, never the proof's.
	run := read(t, "Taskfile.yml")
	if i := strings.Index(run, "  proof-mac-run:\n"); i < 0 || strings.Contains(run[i:i+strings.Index(run[i:], "    cmds:")], "armed") {
		t.Errorf("proof-mac-run names armed, which checks the machine's clone, not the tree the proof proves")
	}
	// linked-tmp is the Linux box's, in proof-go.
	if slices.Contains(depsOf(run, "proof-mac-run"), "linked-tmp") {
		t.Errorf("proof-mac-run runs linked-tmp, which the Linux proof runs")
	}
	for _, c := range []struct {
		name, red string
		code      bool
		want      string
	}{
		{"every step green", "", true, `gates=\d+s go=\d+s race3=\d+s red=none$`},
		{"the control: a red gate", "vuln", false, `gates=\d+s go=\d+s race3=\d+s red=gates$`},
	} {
		files, members := map[string]string{}, ""
		start := strconv.FormatInt(time.Now().Unix()-30, 10) + "\n"
		for _, id := range ids {
			files["out/"+id+".start"] = start
			files["out/"+id+".rc"] = "0\n"
			members += member(id, "on-demand", 1, "")
		}
		if c.red != "" {
			files["out/"+c.red+".rc"] = "1\n"
		}
		p := newPlant(t, spec{files: files, members: members, edit: func(s string) string {
			i := strings.Index(s, "  proof-mac-run:\n")
			j := strings.Index(s[i:], "    vars:\n")
			if i < 0 || j < 0 {
				t.Fatal("the Taskfile has no proof-mac-run with its deps before its vars")
			}
			return s[:i] + "  proof-mac-run:\n    deps: [held-said]\n" + s[i+j:]
		}, tasks: "  held-said:\n    cmds: ['echo held={{.SKEIN_HEAVY_HELD}}']\n"})
		log, proof := filepath.Join(t.TempDir(), "jobs.log"), t.TempDir()
		out, code := p.run(t, pushEnv(fakeSkein(t, log)), "proof-mac", "PROOF_OUT="+proof)
		last := ""
		for l := range strings.Lines(out) {
			if _, line, ok := strings.Cut(l, "] proof-mac: "); ok {
				last = "proof-mac: " + strings.TrimSpace(line)
			}
		}
		if (code == 0) != c.code || !regexp.MustCompile(`^proof-mac: wall=\d+s load=\S+ `+c.want).MatchString(last) {
			t.Errorf("%s: exit %d, last line %q\n%s", c.name, code, last, out)
		}
		if got := textOf(t, filepath.Join(proof, "proof-mac.line")); strings.TrimSpace(got) != last {
			t.Errorf("%s: proof-mac.line %q, want the last line %q", c.name, got, last)
		}
		if got := textOf(t, log); got != "heavy-test\n" || !strings.Contains(out, "held=1") {
			t.Errorf("%s: skein job ran %q, want heavy-test once, and the members told:\n%s", c.name, got, out)
		}
	}
}

// depsOf is the deps list of task in text, a Taskfile, or nil.
func depsOf(text, task string) []string {
	i := strings.Index(text, "\n  "+task+":\n")
	if i < 0 {
		return nil
	}
	m := regexp.MustCompile(`(?s)^\n  [a-z0-9-]+:\n(?:    [^\n]*\n)*?    deps: \[([^\]]*)\]`).FindStringSubmatch(text[i:])
	if m == nil {
		return nil
	}
	return strings.FieldsFunc(m[1], func(r rune) bool { return r == ',' || r == ' ' || r == '\n' })
}
