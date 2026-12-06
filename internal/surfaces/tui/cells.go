package tui

import (
	"strconv"

	"github.com/birdtable/go-console/ui"

	api "github.com/birdtable/skein/internal/app/query/shape"
	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
)

// A Cell is one reading a screen shows: its value where it was read, and
// "unread" with the reason where it was not. A screen draws every number it
// was handed through one, so a reading that failed is never drawn as 0 (R5).
type Cell struct {
	text string
	read bool
}

// notReported is the reason a cell gives when the reader gave none.
const notReported = "not reported"

// Unread is the cell for a reading that failed: "unread: " and why, or "unread: not
// reported" where nothing said why.
func Unread(why string) Cell {
	if why == "" {
		why = notReported
	}
	return Cell{text: "unread: " + why}
}

// Count is n, or Unread(why) where n is nil: a nil count is not 0.
func Count[T ~int | ~int64](n *T, why string) Cell {
	if n == nil {
		return Unread(why)
	}
	return Cell{text: strconv.FormatInt(int64(*n), 10), read: true}
}

// Read is whether the cell holds a value.
func (c Cell) Read() bool { return c.read }

// String is the cell as a table draws it.
func (c Cell) String() string { return c.text }

// Fact is the cell as a strip draws it under label: muted where it is unread.
func (c Cell) Fact(label string) widgets.Fact {
	tone := ui.TonePlain
	if !c.read {
		tone = ui.ToneMuted
	}
	return widgets.Fact{Label: label, Value: c.text, Tone: tone}
}

// Reason is the reason a cell for what draws, where the reader's unread list
// names it: its source and "not readable", as "list not readable", the whole
// of why left to the list itself. It is "" where the list does not name what.
func Reason(unread []api.Unread, what string) string {
	for _, u := range unread {
		if u.What == what {
			return string(u.Source) + " not readable"
		}
	}
	return ""
}

// ReasonFrom is the reason a cell draws for a reading that came from src, where
// the reader's unread list holds something src could not read, as "" where it
// holds nothing from src.
func ReasonFrom(unread []api.Unread, src api.Source) string {
	for _, u := range unread {
		if u.Source == src {
			return string(src) + " not readable"
		}
	}
	return ""
}
