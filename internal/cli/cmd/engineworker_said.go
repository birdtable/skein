package cmd

import "github.com/birdtable/skein/internal/surfaces/cli/ui"

// sayOnChange says what a send failed on when it changes, as warned words
// it, and says again once it goes through.
func sayOnChange(warned, again string) func(error) {
	said := ""
	return func(err error) {
		now := ""
		if err != nil {
			now = err.Error()
		}
		switch {
		case now == said:
		case now != "":
			ui.Warn(warned, now)
		default:
			con.Info(again)
		}
		said = now
	}
}
