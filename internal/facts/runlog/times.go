package runlog

// The seconds a proof's line gives each tier, and the load it ran at: one shape on
// every line a proof writes, key=value to the end of the line, the train's, the Linux box's
// five commands and the seat's head check alike:
//
//	tree <tree>: go=71 race=118 accept=80 lint=30 fuzz=40 load=9.2
//
// A tier is any key whose value is seconds (digits, a fraction, an s if the line writes one);
// load is the 1-minute load average the run read as it started. A word a tier may be instead
// (reused, unreached) and the train's facts (on, start, end, bin) are not times. The times prove
// nothing: a line short of them proves what it proved before (ProvenTree), and gate/budgets.yaml
// judges them.

import (
	"slices"
	"strconv"
	"strings"
)

// Times is what a line says each tier took, in seconds, and the load it ran at.
type Times struct {
	Seconds map[string]float64
	Load    float64
	// LoadRead is whether the line gives a load: an unread load is not 0 (R5).
	LoadRead bool
}

// ReadTimes is the times text gives, and false when it gives none or names a key twice. text is a
// verdict's note, a train line or a head check, whole: only key=value fields are read.
func ReadTimes(text string) (Times, bool) {
	t := Times{Seconds: map[string]float64{}}
	seen := map[string]bool{}
	for f := range strings.FieldsSeq(text) {
		k, v, ok := strings.Cut(strings.TrimRight(f, ",;"), "=")
		// the train's facts (on, start, end, bin) are no tier's seconds
		if !ok || !timeKey(k) || slices.Contains(trainFacts, k) {
			continue
		}
		if seen[k] {
			return Times{}, false
		}
		seen[k] = true
		if k == "load" {
			// a proof on a machine with no load to read says so: not read, never 0 (R5)
			if v == "unread" {
				continue
			}
			n, err := strconv.ParseFloat(v, 64)
			if err != nil || n < 0 {
				return Times{}, false
			}
			t.Load, t.LoadRead = n, true
			continue
		}
		if !seconds.MatchString(v) {
			continue
		}
		n, err := strconv.ParseFloat(strings.TrimSuffix(v, "s"), 64)
		if err != nil {
			continue
		}
		t.Seconds[k] = n
	}
	return t, len(t.Seconds) > 0 || t.LoadRead
}

// timeKey is a key a proof's line may write: lowercase letters, digits and hyphens, from a letter.
func timeKey(k string) bool {
	if k == "" || k[0] < 'a' || k[0] > 'z' {
		return false
	}
	for _, r := range k {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' {
			return false
		}
	}
	return true
}
