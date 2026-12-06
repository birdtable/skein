package runlog

// The train's verdict line: the one shape make train writes,
// in the note of a proven E2E verdict,
//
//	tree <tree>: train on=<os> start=<utc> end=<utc> go=<s> race=<s> accept=<s> lint=<s>
//	  fuzz=<s> secrets=<s> vuln=<s|reused> schema=<s> page=<s|unreached> browser=<s|unreached>
//	  bin=<digests> load=<load>
//
// A tier missing, or reading anything but its seconds (or reused, or unreached, where the line
// allows them), proves nothing: "skipped" is not a number of seconds (R9). The first train line
// in a text ends the old forms, "tree <hash>: make verify" and the Linux box's five commands.
// load, the 1-minute load as the train started, is read with the seconds (times.go) and owed by
// no proof yet.

import (
	"regexp"
	"strings"
)

// trainTier is one tier the train owes and the one word, besides seconds, that its value may be.
type trainTier struct{ key, word string }

// trainTiers are the tiers a train line owes, each with its seconds.
var trainTiers = []trainTier{
	{"go", ""}, {"race", ""}, {"accept", ""}, {"lint", ""}, {"fuzz", ""}, {"secrets", ""},
	{"vuln", "reused"}, {"schema", ""}, {"page", "unreached"}, {"browser", "unreached"},
}

// trainFacts are the fields a train line names that are not tiers: where it ran, when, and the
// digests of the binaries it built. Each must be there and say something.
var trainFacts = []string{"on", "start", "end", "bin"}

// trainRun is "tree <hash>: train " and what follows it.
var trainRun = regexp.MustCompile(`\btree ([0-9a-f]{7,40}): train(?: |$)`)

// seconds is a tier's time: digits, a fraction if any, and an s if the line writes one.
var seconds = regexp.MustCompile(`^[0-9]+(?:\.[0-9]+)?s?$`)

// trainShaped is whether a note opens a train line, read or not: the line that ends the old
// forms. A line that is short of a tier still marks the cutover, it only proves nothing.
func trainShaped(note string) bool { return trainRun.MatchString(note) }

// trainComplete is whether rest, the note after "train", holds every owed tier as its seconds
// (or its one allowed word) and every fact. A repeated key or a field that is no key=value is
// not complete.
func trainComplete(rest string) bool {
	got := map[string]string{}
	for _, f := range strings.Fields(rest) {
		k, v, ok := strings.Cut(f, "=")
		if !ok || k == "" {
			return false
		}
		if _, dup := got[k]; dup {
			return false
		}
		got[k] = v
	}
	for _, t := range trainTiers {
		v, ok := got[t.key]
		if !ok || !seconds.MatchString(v) && (t.word == "" || v != t.word) {
			return false
		}
	}
	for _, k := range trainFacts {
		if got[k] == "" {
			return false
		}
	}
	return true
}

// trainHash is the hash note names tree by in a complete train line, "" for none.
func trainHash(note, tree string) string {
	return named(trainRun, note, tree, func(rest string) bool { return !trainComplete(rest) })
}
