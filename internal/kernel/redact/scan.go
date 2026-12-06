package redact

import (
	"cmp"
	"slices"

	"github.com/birdtable/go-run/redact/shape"
)

// A Hit is where one rule matched: the rule's id, and the byte offset and
// length of the stretch the replacer takes out (after a kept "key=" prefix).
// It holds no text, so a caller that only needs to know a secret was there
// never carries the secret.
type Hit struct {
	Rule        string
	Offset, Len int
}

// Scan is every stretch of text the replacer takes out, by its rule, in
// the order of the text. It runs New's rules in the replacer's order, and a
// match that overlaps one an earlier rule found is that rule's alone, as
// the replacer's mark would have hidden it from the later one.
func Scan(text string) []Hit { return ScanRules(append(shape.Common(), Own()...), text) }

// ScanRules is Scan over rules, in their order: a set of rules built by a
// layer above the kernel scans through it.
func ScanRules(rules []shape.Rule, text string) []Hit {
	var hits []Hit
	for _, r := range rules {
		for _, m := range r.Pattern.FindAllStringSubmatchIndex(text, -1) {
			start, end := m[0], m[1]
			if r.Keep > 0 && m[2*r.Keep+1] >= 0 {
				start = m[2*r.Keep+1]
			}
			if end <= start || overlaps(hits, start, end) {
				continue
			}
			hits = append(hits, Hit{Rule: r.ID, Offset: start, Len: end - start})
		}
	}
	slices.SortFunc(hits, func(a, b Hit) int { return cmp.Compare(a.Offset, b.Offset) })
	return hits
}

func overlaps(hits []Hit, start, end int) bool {
	return slices.ContainsFunc(hits, func(h Hit) bool { return start < h.Offset+h.Len && h.Offset < end })
}
