// Package retention is the arithmetic of how long the record keeps a
// field: a retention is set per class and per source, and a
// source's that is shorter than its class's wins. It is pure; the upkeep
// and `forget`'s dry run call it.
package retention

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/domain/governance/contract"
)

// Day and Year are the spans skein.toml writes retention in. A year is 365
// days, so "7y" is the same length on every machine.
const (
	Day  = 24 * time.Hour
	Year = 365 * Day
)

// Config is the retention a project set: a span per class and a span per
// source. A class or source with no entry has none set; a span of zero or
// less is refused when parsed, so it is never read as "delete at once".
type Config struct {
	Class  map[contract.Class]time.Duration
	Source map[string]time.Duration
}

// A Result is how long to keep: For, or for ever when Keep is set. Keep is
// what unset on both gives (the capture is never deleted by
// default).
type Result struct {
	For  time.Duration
	Keep bool
}

// String is the result as skein.toml writes it: "keep" or a span in days.
func (r Result) String() string {
	if r.Keep {
		return "keep"
	}
	return fmt.Sprintf("%dd", int64(r.For/Day))
}

// Retention is how long a field of class from source is kept under cfg. The
// shorter of the two set spans wins; one set wins alone; neither set is
// keep.
func Retention(class contract.Class, source string, cfg Config) Result {
	c, cok := cfg.Class[class]
	s, sok := cfg.Source[source]
	switch {
	case cok && sok:
		return Result{For: min(c, s)}
	case cok:
		return Result{For: c}
	case sok:
		return Result{For: s}
	}
	return Result{Keep: true}
}

// ParseSpan reads a span written as a whole number and d or y: "90d", "7y".
// Anything else, and a span of nothing, is refused.
func ParseSpan(s string) (time.Duration, error) {
	unit := Day
	switch {
	case strings.HasSuffix(s, "d"):
	case strings.HasSuffix(s, "y"):
		unit = Year
	default:
		return 0, fmt.Errorf("%q is not a span: a number and d or y, as 90d or 7y", s)
	}
	n, err := strconv.ParseInt(s[:len(s)-1], 10, 32)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("%q is not a span: a number above 0 and d or y, as 90d or 7y", s)
	}
	return time.Duration(n) * unit, nil
}
