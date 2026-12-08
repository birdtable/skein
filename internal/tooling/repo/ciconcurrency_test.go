package repo

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// ciTopBlock is the lines of wf's top-level key, each without its first two spaces, or nil when
// wf has no such key.
func ciTopBlock(wf, key string) []string {
	var out []string
	in := false
	for l := range strings.Lines(wf) {
		l = strings.TrimRight(l, "\n")
		switch {
		case l == key+":":
			in = true
		case in && strings.HasPrefix(l, "  "):
			out = append(out, l[2:])
		case in && strings.TrimSpace(l) != "" && !strings.HasPrefix(l, "#"):
			return out
		}
	}
	return out
}

// ciTriggers is the events wf's `on:` names.
func ciTriggers(wf string) []string {
	var out []string
	for _, l := range ciTopBlock(wf, "on") {
		if !strings.HasPrefix(l, " ") && !strings.HasPrefix(l, "#") && strings.Contains(l, ":") {
			out = append(out, strings.TrimSpace(l[:strings.Index(l, ":")]))
		}
	}
	return out
}

// ciConcurrencyFault is what is wrong with wf's concurrency, or "": it has a group and a
// cancel-in-progress, and that cancels nothing on main or a tag. A plain true holds only for a
// workflow started by pull requests alone; an expression holds when one of its terms keeps it to a
// pull request's event, or two keep it off main and off the tags.
func ciConcurrencyFault(wf string) string {
	block := ciTopBlock(wf, "concurrency")
	if block == nil {
		return "declares no concurrency, so a superseded run is left running"
	}
	value := func(key string) (string, bool) {
		for _, l := range block {
			if v, ok := strings.CutPrefix(l, key+":"); ok {
				return strings.TrimSpace(v), true
			}
		}
		return "", false
	}
	if _, ok := value("group"); !ok {
		return "its concurrency names no group"
	}
	cancel, ok := value("cancel-in-progress")
	switch {
	case !ok:
		return "its concurrency does not say whether a newer run cancels the one before it"
	case cancel == "false":
		return ""
	case cancel == "true":
		if slices.ContainsFunc(ciTriggers(wf), func(e string) bool { return e != "pull_request" }) {
			return fmt.Sprintf("cancels in progress on every event, and %v reach main or a tag", ciTriggers(wf))
		}
		return ""
	}
	terms := ciTerms(cancel)
	if slices.Contains(terms, "github.event_name == 'pull_request'") ||
		slices.Contains(terms, "github.ref != 'refs/heads/main'") && slices.Contains(terms, "!startsWith(github.ref, 'refs/tags/')") {
		return ""
	}
	return "cancel-in-progress can cancel a run on main or a tag: " + cancel
}

// Every workflow under .github/workflows declares its concurrency: a newer run of a pull request
// or a branch cancels the one it supersedes, and a run on main, of a tag or of a release is never
// cancelled.
//
// What it costs when this fails: a superseded run holds the organisation's runners until a person
// or a script cancels it, or a newer run cancels main's or a tag's, which nothing then proves.
func TestEveryWorkflowCancelsASupersededRunButNeverMainsOrATags(t *testing.T) {
	t.Parallel()
	read := 0
	for _, p := range filesIn(t, func(rel string) bool {
		return strings.HasPrefix(rel, ".github/workflows/") && strings.HasSuffix(rel, ".yml")
	}) {
		read++
		if f := ciConcurrencyFault(readRepoFile(t, p)); f != "" {
			t.Errorf("%s %s", p, f)
		}
	}
	if read == 0 {
		t.Fatal("no workflow was read")
	}
	head := "on:\n  push:\n    branches: [main]\n  pull_request:\n\n"
	for wf, want := range map[string]bool{
		head + "jobs:\n": false,
		head + "concurrency:\n  cancel-in-progress: false\n":                                                                                            false,
		head + "concurrency:\n  group: g\n":                                                                                                             false,
		head + "concurrency:\n  group: g\n  cancel-in-progress: true\n":                                                                                 false,
		head + "concurrency:\n  group: g\n  cancel-in-progress: ${{ !startsWith(github.head_ref, 'drain-') }}\n":                                        false,
		head + "concurrency:\n  group: g\n  cancel-in-progress: ${{ github.ref != 'refs/heads/main' }}\n":                                               false,
		head + "concurrency:\n  group: g\n  cancel-in-progress: false\n":                                                                                true,
		head + "concurrency:\n  group: g\n  cancel-in-progress: ${{ github.event_name == 'pull_request' && x }}\n":                                      true,
		head + "concurrency:\n  group: g\n  cancel-in-progress: ${{ github.ref != 'refs/heads/main' && !startsWith(github.ref, 'refs/tags/') && x }}\n": true,
		"on:\n  pull_request:\n    types: [opened]\n\nconcurrency:\n  group: g\n  cancel-in-progress: true\n":                                           true,
	} {
		if got := ciConcurrencyFault(wf) == ""; got != want {
			t.Errorf("planted workflow held %v, want %v: %q", got, want, wf)
		}
	}
}
