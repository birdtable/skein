package cmd

import (
	"fmt"

	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// printStrangers says the sessions here that skein did not start, left alone,
// and how many run elsewhere on the machine. Where a session list was not
// read it says so, never that there are none.
func printStrangers(r StatusReport, o StatusOptions) {
	if r.NoList != "" && (o.Others || len(r.Others) > 0) {
		con.Log("")
		con.Log("%s", con.Attn("sessions here that skein did not start: unread"))
	}
	if len(r.Others) == 0 && o.Others && r.NoList == "" {
		con.Log("")
		con.Log("%s", con.Note("no session here that skein did not start"))
	}
	if len(r.Others) > 0 {
		con.Log("")
		con.Log("%s", con.Note(plural(len(r.Others), "session", "sessions")+" here that skein did not start, left alone"))
		if o.Others {
			for _, s := range r.Others {
				con.Info("%s%s%s", con.Column(fmt.Sprint(s.PID), 8), con.Column(paint(s.State), 22), ui.Name(s.Cwd))
			}
		}
	}
	if r.Elsewhere > 0 {
		con.Log("%s", con.Note(plural(r.Elsewhere, "other session", "other sessions")+" on this machine, outside the project's folders"))
	}
}
