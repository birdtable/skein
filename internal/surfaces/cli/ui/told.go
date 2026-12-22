package ui

import look "github.com/birdtable/go-console/ui"

// A Told holds the failure last said of one thing a loop tries again and
// again, so it is said when it changes and never every round (R9).
type Told struct{ said string }

// Tell warns of failed on s, by warn, where it is not what was said last,
// and says gone on it once nothing fails after a failure.
func (t *Told) Tell(s *look.Session, failed error, warn, gone string) {
	now := ""
	if failed != nil {
		now = failed.Error()
	}
	switch {
	case now == t.said:
	case now != "":
		WarnOn(s, warn, now)
	default:
		s.Info("%s", gone)
	}
	t.said = now
}
