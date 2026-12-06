package main

import (
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// browsersAsked is the browser check of a task's cmds: the words after gate browsers.
var browsersAsked = regexp.MustCompile(`\{\{\.GATE\}\} browsers ((?:chromium|webkit|firefox)(?: (?:chromium|webkit|firefox))*)`)

// browserChecks is, by task in text, a Taskfile, the browsers its cmds ask gate browsers for,
// space-separated, for each task that asks.
func browserChecks(text string) map[string]string {
	_, body, _ := strings.Cut(text, "\ntasks:\n")
	names, chunks := taskHead.FindAllStringSubmatch(body, -1), taskHead.Split(body, -1)[1:]
	got := map[string]string{}
	for i, chunk := range chunks {
		if m := browsersAsked.FindStringSubmatch(chunk); m != nil {
			got[names[i][1]] = m[1]
		}
	}
	return got
}

// Test (#3450, carried from main's TestEachBrowserTierChecksOnlyTheBrowsersItRuns): each task
// that drives a browser checks for the browsers it runs and no other. page-tests and the
// Chromium journeys run Chromium alone and ask for it alone; smoke, parity, the screens and
// the journeys in both engines need WebKit too and ask for both. The control plants a
// Chromium-only task asking for WebKit as well, which must show up as a difference.
//
// What it costs when this fails: a Chromium-only member refuses to start on a box whose
// WebKit is missing, so a proof waits on an install it never uses, or a WebKit run starts
// with no WebKit and fails late.
func TestEachBrowserTaskChecksOnlyTheBrowsersItRuns(t *testing.T) {
	t.Parallel()
	want := map[string]string{
		"page-tests":        "chromium",
		"journeys-chromium": "chromium",
		"smoke":             "chromium webkit",
		"parity":            "chromium webkit",
		"screens":           "chromium webkit",
		"e2e":               "chromium webkit",
		"parity-quick":      "chromium webkit",
	}
	text := read(t, "Taskfile.yml")
	got := browserChecks(text)
	for _, name := range slices.Sorted(maps.Keys(want)) {
		if got[name] != want[name] {
			t.Errorf("%s asks gate browsers for %q, want %q", name, got[name], want[name])
		}
	}
	for _, name := range slices.Sorted(maps.Keys(got)) {
		if _, ok := want[name]; !ok {
			t.Errorf("%s asks gate browsers for %q and this test does not know it: add it with the browsers it runs", name, got[name])
		}
	}
	planted := browserChecks(strings.Replace(text, "{{.GATE}} browsers chromium && cd e2e && node page/run.mjs", "{{.GATE}} browsers chromium webkit && cd e2e && node page/run.mjs", 1))
	if planted["page-tests"] == want["page-tests"] {
		t.Error("page-tests asking for WebKit too was not seen, so the test cannot tell")
	}
}
