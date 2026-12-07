// Package retain is the words the roster's [record] and the rules on the
// record's content share: the names of the content classes and the spans a
// retention is written in.
package retain

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/nearest"
)

// The classes' names.
const (
	Full     = "full"
	Redacted = "redacted"
	Hash     = "hash"
	Pointer  = "pointer"
)

// Classes are the four, most kept first.
func Classes() []string { return []string{Full, Redacted, Hash, Pointer} }

// CheckClass refuses a name that is not one of Classes, with the nearest of
// the four when one is close.
func CheckClass(s string) error {
	if slices.Contains(Classes(), s) {
		return nil
	}
	msg := fmt.Sprintf("%q is not a class: one of %s", s, strings.Join(Classes(), ", "))
	if near := nearest.Name(s, Classes()); near != "" {
		return fmt.Errorf("%s. Did you mean %s?", msg, near)
	}
	return fmt.Errorf("%s", msg)
}

// Day and Year are the spans skein.toml writes retention in. A year is 365
// days, so "7y" is the same length on every machine.
const (
	Day  = 24 * time.Hour
	Year = 365 * Day
)

// ParseSpan reads a span written as a whole number and d or y: "90d", "7y".
// Anything else, a span of nothing and one too long to hold are refused.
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
	if err != nil || n <= 0 || time.Duration(n) > (1<<63-1)/unit {
		return 0, fmt.Errorf("%q is not a span: a number above 0 and d or y, as 90d or 7y", s)
	}
	return time.Duration(n) * unit, nil
}
