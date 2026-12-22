package ledger

import "time"

// RemoteLinks is what the log says of a run's Remote Control link since its last
// start, resume or adoption.
type RemoteLinks struct {
	// RanOn is the account that start's line names, "" for one that names
	// none, and Relinked the one a relink last linked the run on.
	RanOn    string `json:"ran_on,omitempty"`
	Relinked string `json:"relinked,omitempty"`
	// UnlinkedOn is the account the last tries saw no link on, Unlinks how
	// many there were for it since the run was last linked, and UnlinkWhy the
	// last one's reason.
	UnlinkedOn string `json:"unlinked_on,omitempty"`
	Unlinks    int    `json:"unlinks,omitempty"`
	UnlinkWhy  string `json:"unlink_why,omitempty"`
}

// with is k with l, the run's agent's next line, read.
func (k RemoteLinks) with(l Line) RemoteLinks {
	switch l.Action {
	case Started, Resumed, Adopted:
		return RemoteLinks{RanOn: l.Account}
	case Relinked:
		return RemoteLinks{RanOn: k.RanOn, Relinked: l.Account}
	case Unlinked:
		if k.UnlinkedOn != l.Account {
			k.UnlinkedOn, k.Unlinks = l.Account, 0
		}
		k.Unlinks, k.UnlinkWhy = k.Unlinks+1, l.Reason
	}
	return k
}

// RemoteLinksOf is agent's RemoteLinks in lines.
func RemoteLinksOf(lines []Line, agent string) RemoteLinks {
	var k RemoteLinks
	for _, l := range lines {
		if l.Agent == agent {
			k = k.with(l)
		}
	}
	return k
}

// Runs is agent's LastRan, Unended and RemoteLinks in lines, the fields of the
// plan's own Runs, which converts it.
type Runs struct {
	Last       time.Time
	Unended    []time.Time
	RanOn      string
	Relinked   string
	UnlinkedOn string
	Unlinks    int
	UnlinkWhy  string
}

func runs(last time.Time, unended []time.Time, k RemoteLinks) Runs {
	return Runs{Last: last, Unended: unended, RanOn: k.RanOn, Relinked: k.Relinked, UnlinkedOn: k.UnlinkedOn, Unlinks: k.Unlinks, UnlinkWhy: k.UnlinkWhy}
}

// RunsOf is agent's Runs in lines.
func RunsOf(lines []Line, agent string) Runs {
	return runs(LastRan(lines, agent), Unended(lines, agent), RemoteLinksOf(lines, agent))
}
