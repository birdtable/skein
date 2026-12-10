package cmd

// What the morning report hands the night's verdict, and how it says it.

import (
	"time"

	"github.com/birdtable/skein/internal/app/statusread"
	morning "github.com/birdtable/skein/internal/report"
)

// ReportOptions are report's flags.
type ReportOptions struct {
	File  string
	Since string
	JSON  bool
	// Check prints the night's verdict and ends 0, 1 or 4 by it.
	Check bool
}

// readJudged adds to in what j read: the notes agents' inboxes hold, the
// events not yet taken in and the starts past the limit, with heldAfter the
// time past which a hold is overdue.
func readJudged(in *morning.Inputs, j statusread.Judged, heldAfter time.Duration) {
	for _, h := range j.Held {
		in.Held = append(in.Held, morning.Held(h))
	}
	in.NoteHeldAfter, in.Unsent, in.UnsentErr = heldAfter, j.Unsent, j.UnsentErr
	in.PastLimit, in.LedgerRead, in.LedgerErr = j.PastLimit, j.LedgerRead, j.LedgerErr
}

// printVerdict says the night's verdict, as --json or in words, and returns
// its exit code.
func printVerdict(v morning.Verdict, asJSON bool) int {
	if asJSON {
		printJSON(v)
		return v.Code
	}
	switch {
	case v.Clean:
		con.Info("%s", con.Good("The night is clean: nothing open, nothing unread."))
	case v.Code == morning.CheckUnread:
		con.Info("%s", con.Attn("The night can't be judged: something was not read."))
	default:
		con.Info("%s", con.Attn("The night is not clean: something stands open."))
	}
	for _, r := range v.Reasons {
		con.Info("- %s", r)
	}
	return v.Code
}
