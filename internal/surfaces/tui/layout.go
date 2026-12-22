package tui

import "strconv"

// The smallest terminal the app draws on. Below it the frame is one line saying so,
// never a broken screen.
const (
	MinWidth  = 60
	MinHeight = 16
)

// tooSmall is the one line a terminal below the minimum gets, or "" when it is big enough.
func tooSmall(width, height int) string {
	if width >= MinWidth && height >= MinHeight {
		return ""
	}
	return "skein needs " + strconv.Itoa(MinWidth) + "x" + strconv.Itoa(MinHeight) +
		" at least; this terminal is " + strconv.Itoa(width) + "x" + strconv.Itoa(height)
}
