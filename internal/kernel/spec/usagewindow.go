package spec

import "time"

// A UsageWindow is one of an account's usage windows as the switcher read
// it: how full, in percent, nil where the account has no such window, and
// when it resets, nil unread.
type UsageWindow struct {
	Pct   *float64
	Reset *time.Time
}
