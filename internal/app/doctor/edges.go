package doctor

// doctor --edges (#2509): every adapter skein links, whether the
// roster names it, and the outside calls it made, from the record. The
// links and the calls are handed in, app/edges' own, read where the command
// is wired; an adapter linked and never called is still a row, with no
// calls, so what was not called is seen as plainly as what was.

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// EdgeWindow is how far back doctor --edges reads the record.
const EdgeWindow = 7 * 24 * time.Hour

// A Link is one adapter the binary links, as app/edges registers it: its
// name, which way its calls go, what they speak, and how a guard on it
// fails.
type Link struct {
	Adapter, Direction, Protocol, R9 string
}

// An Edge is one adapter as doctor --edges reports it: as linked, whether
// the roster names it, and its calls in the window.
type Edge struct {
	Adapter   string `json:"adapter"`
	Direction string `json:"direction,omitempty"`
	Protocol  string `json:"protocol,omitempty"`
	R9        string `json:"r9,omitempty"`
	// Linked is whether this binary links the adapter; one that is not was
	// only met in the record, made by another build.
	Linked bool `json:"linked"`
	// Named is whether the roster names the adapter (Uses.Names).
	Named bool `json:"named"`
	Calls int  `json:"calls"`
	// Failed is how many of them failed or were refused.
	Failed int        `json:"failed"`
	Last   *time.Time `json:"last,omitempty"`
	// LastError is the latest failed or refused call: its op, outcome and
	// reason code, and when; "" for none.
	LastError string `json:"lastError,omitempty"`
}

// An EdgesReport is doctor --edges: since when the record was read, a row
// for each adapter, and what of the record could not be read.
type EdgesReport struct {
	Since  time.Time `json:"since"`
	Edges  []Edge    `json:"edges"`
	Unread []string  `json:"unread"`
}

// A Uses is what the roster names of the adapters: the launchers and the
// runtimes its agents run under.
type Uses struct{ Launchers, Runtimes []string }

// Names is whether u names adapter, among launchers, every launcher the
// binary links. A launcher's and a runtime's adapters are the roster's
// choice, and so is an adapter of a family named for a launcher, which
// comes with it; every other adapter is skein's own and named on every
// machine.
func (u Uses) Names(adapter string, launchers []string) bool {
	family, rest, _ := strings.Cut(adapter, "/")
	name, _, _ := strings.Cut(rest, "/")
	switch {
	case family == "launcher":
		return slices.Contains(u.Launchers, name)
	case family == "runtime":
		return slices.Contains(u.Runtimes, name)
	case slices.Contains(launchers, family):
		return slices.Contains(u.Launchers, family)
	}
	return true
}

// Edges is a row for each adapter of linked, and for each the record met
// that linked lacks, by name, with calls counted from called, the record's
// sums.
func Edges(linked []Link, u Uses, called []spec.EventSum) []Edge {
	rows, isLinked, failedAt := map[string]*Edge{}, map[string]bool{}, map[string]time.Time{}
	var launchers []string
	for _, l := range linked {
		rows[l.Adapter] = &Edge{Adapter: l.Adapter, Direction: l.Direction, Protocol: l.Protocol, R9: l.R9, Linked: true}
		isLinked[l.Adapter] = true
		if name, ok := strings.CutPrefix(l.Adapter, "launcher/"); ok {
			launchers = append(launchers, name)
		}
	}
	for _, c := range called {
		name := rowOf(c.Adapter, c.Op, isLinked)
		e, ok := rows[name]
		if !ok {
			e = &Edge{Adapter: name}
			rows[name] = e
		}
		e.Calls += c.Count
		if at := c.Latest; e.Last == nil || at.After(*e.Last) {
			e.Last = &at
		}
		if c.Outcome == spec.OutcomeOK {
			continue
		}
		e.Failed += c.Count
		if last, ok := failedAt[name]; !ok || !c.Latest.Before(last) {
			failedAt[name] = c.Latest
			e.LastError = fmt.Sprintf("%s %s %s at %s", c.Op, c.Outcome, c.Reason, c.Latest.UTC().Format("2006-01-02 15:04Z"))
		}
	}
	out := make([]Edge, 0, len(rows))
	for _, e := range rows {
		e.Named = u.Names(e.Adapter, launchers)
		out = append(out, *e)
	}
	slices.SortFunc(out, func(a, b Edge) int { return strings.Compare(a.Adapter, b.Adapter) })
	return out
}

// rowOf is the linked adapter a call of the record is under. The record
// names a launcher's and a runtime's calls by their family, with the name
// leading the op ("launcher", "<name>.start"), and an account reader's by
// "account": so a call is under its own adapter where that is linked; else,
// for an op that leads with a name, the adapter of that name, or its
// session list's; else the one adapter linked under it; else its own name,
// a row that is not linked.
func rowOf(adapter, op string, linked map[string]bool) string {
	if linked[adapter] {
		return adapter
	}
	base := adapter
	if name, rest, ok := strings.Cut(op, "."); ok {
		base = adapter + "/" + name
		if rest == "session_list" && linked[base+"/sessions"] {
			return base + "/sessions"
		}
		if linked[base] {
			return base
		}
	}
	var under []string
	for a := range linked {
		if strings.HasPrefix(a, base+"/") {
			under = append(under, a)
		}
	}
	if len(under) == 1 {
		return under[0]
	}
	return base
}
