package cmd

// doctor --edges (#2509): every adapter this binary links,
// whether the roster names it, and its outside calls from the record,
// app/edges' links and record composed by app/doctor. An adapter the roster
// does not name is greyed.

import (
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/app/doctor"
	"github.com/birdtable/skein/internal/app/edges"
	"github.com/birdtable/skein/internal/kernel/ending"
)

// DoctorEdgesOptions are doctor --edges' flags: the JSON form, and the
// roster whose launchers and runtimes are named, "" for none.
type DoctorEdgesOptions struct {
	JSON bool
	File string
}

// DoctorEdges reads and prints doctor --edges at the clock's now.
func DoctorEdges(o DoctorEdgesOptions) int { return doctorEdges(o, time.Now) }

// doctorEdges is doctor --edges at now: 0 when the record read, and failed
// when some of it could not be.
func doctorEdges(o DoctorEdgesOptions, now func() time.Time) int {
	r := doctor.EdgesReport{Edges: []doctor.Edge{}, Unread: []string{}}
	if dirs, unread := FoldersOrUnread(); unread != "" {
		r.Unread = append(r.Unread, unread)
	} else {
		var u doctor.Uses
		if t := loadedRoster(dirs, o.File); t != nil {
			u.Launchers, u.Runtimes = t.Uses()
		}
		at := now()
		r.Since = at.Add(-doctor.EdgeWindow).UTC()
		called, unread := doctor.Called(dirs, r.Since, at)
		var linked []doctor.Link
		for _, l := range edges.Linked() {
			linked = append(linked, doctor.Link(l))
		}
		r.Edges, r.Unread = doctor.Edges(linked, u, called), append(r.Unread, unread...)
	}
	code := min(len(r.Unread), ending.Code(ending.Failed))
	if o.JSON {
		if c := printJSON(r, code); c != 0 {
			return c
		}
		return code
	}
	printEdges(r)
	return code
}

// printEdges is a line for each adapter: its calls and last error, the
// ones the roster does not name, or the binary does not link, in a note's
// grey, then what was not read.
func printEdges(r doctor.EdgesReport) {
	con.Log("%s %s", con.Column("edges", 14), con.Note("calls since "+r.Since.Format("2006-01-02 15:04Z")+", from the record"))
	for _, e := range r.Edges {
		line := fmt.Sprintf("%d calls", e.Calls)
		if e.Failed > 0 {
			line += fmt.Sprintf(", %d failed, last %s", e.Failed, e.LastError)
		}
		if e.Last != nil {
			line += ", last call " + e.Last.UTC().Format("2006-01-02 15:04Z")
		}
		if !e.Linked {
			line += "; not linked"
		}
		if !e.Named {
			line += "; not named by the roster"
		}
		if e.Direction != "" {
			line += " (" + e.Direction + ")"
		}
		if !e.Named || !e.Linked {
			line = con.Note(line)
		}
		con.Log("%s %s", con.Column(e.Adapter, 24), line)
	}
	printEach(con.Bad, "not read: ", r.Unread)
}
