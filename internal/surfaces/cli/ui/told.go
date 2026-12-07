package ui

// A Told holds the failure last said of one thing a loop tries again and
// again, so it is said when it changes and never every round (R9).
type Told struct{ said string }

// Tell warns of failed, by warn, where it is not what was said last, and
// says gone through info once nothing fails after a failure.
func (t *Told) Tell(info func(string, ...any), failed error, warn, gone string) {
	now := ""
	if failed != nil {
		now = failed.Error()
	}
	switch {
	case now == t.said:
	case now != "":
		Warn(warn, now)
	default:
		info("%s", gone)
	}
	t.said = now
}
