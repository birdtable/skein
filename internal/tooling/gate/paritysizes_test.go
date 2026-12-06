package main

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Test (G-593, #532, carried from main's TestParityRunsAt1512And2560AndOnlyMakeParityRunsThem):
// the full parity runs at 1512×982, where the spec is drawn, and at 2560×1440, where its wide
// frames are, and only the parity tasks start the checker: parity, parity-quick, and the
// release, which runs parity by name. verify, the push tiers and the Mac's proof check the
// stamp and never run the checker. The control plants the checker in another task.
//
// What it costs when this fails: the view's two sizes go undrawn again and a wide screen drifts
// from the design unseen, or every verify pays for sixteen more comparisons per engine.
func TestParityRunsAt1512And2560AndOnlyTheParityTasksRunIt(t *testing.T) {
	t.Parallel()
	// the sizes are e2e/parity/matrix.json's, the file the parity stamp holds (#3566)
	var matrix struct{ Sizes [][2]int }
	if err := json.Unmarshal([]byte(read(t, "e2e/parity/matrix.json")), &matrix); err != nil || len(matrix.Sizes) == 0 {
		t.Fatalf("e2e/parity/matrix.json holds no sizes: %v", err)
	}
	for _, want := range [][2]int{{1512, 982}, {2560, 1440}} {
		if !slices.Contains(matrix.Sizes, want) {
			t.Errorf("parity's sizes lack %dx%d: %v", want[0], want[1], matrix.Sizes)
		}
	}
	if !strings.Contains(read(t, "e2e/parity/run.mjs"), "matrix.json") {
		t.Error("e2e/parity/run.mjs does not read matrix.json, so the sizes it holds are not the ones run")
	}
	runners := func(text string) []string {
		_, body, _ := strings.Cut(text, "\ntasks:\n")
		names, chunks := taskHead.FindAllStringSubmatch(body, -1), taskHead.Split(body, -1)[1:]
		var got []string
		for i, chunk := range chunks {
			// what the task runs, not its desc, which may name the checker that calls it
			if _, cmds, ok := strings.Cut(chunk, "    cmds:"); ok && strings.Contains(cmds, "parity/run.mjs") {
				got = append(got, names[i][1])
			}
		}
		return got
	}
	text := read(t, "Taskfile.yml")
	if got := runners(text); !slices.Equal(got, []string{"parity", "parity-quick"}) {
		t.Errorf("the tasks that start the parity checker are %v, want parity and parity-quick alone", got)
	}
	for _, tier := range []string{"tier-pre-push", "tier-verify", "proof-mac-run"} {
		if slices.Contains(depsOf(text, tier), "parity") {
			t.Errorf("%s runs the full parity; only the parity tasks and the release run it", tier)
		}
	}
	planted := text + "\n  sneak:\n    cmds: ['cd e2e && node parity/run.mjs']\n"
	if slices.Equal(runners(planted), []string{"parity", "parity-quick"}) {
		t.Error("a planted task starting the checker was not seen, so the test cannot tell")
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
