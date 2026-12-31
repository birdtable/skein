package claude

// The session list, per config home, in this order: Claude's
// own list first, the record files when the list can't be read and for the
// two keys it lacks, and the homes merged by session id.

import (
	"cmp"
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/birdtable/skein/internal/adapters/runtime/claude/read"
	"github.com/birdtable/skein/internal/kernel/redact"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/step"
)

// A Home is one Claude config home: spec's, so the commands name a home
// without this package.
type Home = spec.Home

// A Listing is every session the homes hold, and what could not be read:
// spec's SessionListing.
type Listing = spec.SessionListing

// List is the package's List in homes, through c's Runner: spec.SessionLister.
func (c *Claude) List(ctx context.Context, alive spec.Liveness, homes []Home) Listing {
	return List(ctx, c.runner(), alive, homes)
}

// List is the session list of every home, merged. It never fails: a
// home that can't be read is in Unread, and its sessions are unknown. alive
// is the process table's word on a record the list left out (proc.Alive);
// nil reads every such pid as unread, so the record is kept.
func List(ctx context.Context, run Runner, alive spec.Liveness, homes []Home) Listing {
	if run == nil {
		run = Exec
	}
	type one struct {
		reads  []spec.SessionRead
		unread []string
		noList error
	}
	got := make([]one, len(homes))
	var wg sync.WaitGroup
	for i, h := range homes {
		wg.Go(func() {
			err := step.Guard(ctx, func() error {
				got[i].reads, got[i].unread, got[i].noList = listHome(ctx, run, alive, h)
				return nil
			})()
			if err != nil { // a home lost to a panic has no list read, which holds a start
				lost := fmt.Errorf("%s: %w", h.Label, err)
				got[i] = one{unread: []string{lost.Error()}, noList: lost}
			}
		})
	}
	wg.Wait()
	var all []spec.SessionRead
	var l Listing
	for _, g := range got {
		all = append(all, g.reads...)
		l.Unread = append(l.Unread, g.unread...)
		if g.noList != nil {
			l.NoList, l.NoListErrs = append(l.NoList, g.noList.Error()), append(l.NoListErrs, g.noList)
		}
	}
	l.Reads = dedupe(all)
	return l
}

// listHome is one home's sessions: the list, with each entry's procStart,
// statusUpdatedAt and version from its record; or the records alone when
// the list can't be read, with why it couldn't.
func listHome(ctx context.Context, run Runner, alive spec.Liveness, h Home) ([]spec.SessionRead, []string, error) {
	var unread []string
	recs, recErr := read.Records(filepath.Join(h.Dir, "sessions"))
	out, err := run(ctx, Call{Args: []string{subAgents, "--json"}, ConfigDir: h.ConfigDir()})
	var listed []Listed
	if err == nil {
		var bad int
		listed, bad, err = ParseAgents(out)
		if err == nil && bad > 0 {
			unread = append(unread, fmt.Sprintf("%s: %d entries of claude agents --json were not objects", h.Label, bad))
		}
	}
	if err != nil {
		if !strings.HasPrefix(err.Error(), binary+" ") {
			err = fmt.Errorf("claude agents --json: %w", err)
		}
		noList := fmt.Errorf("%s: %w", h.Label, err)
		unread = append(unread, noList.Error())
		if recErr != nil {
			return nil, append(unread, fmt.Sprintf("%s: the session records: %v", h.Label, recErr)), noList
		}
		for i := range recs {
			recs[i].Home = h.Label
		}
		return recs, unread, noList
	}
	if recErr != nil {
		unread = append(unread, fmt.Sprintf("%s: the session records, for procStart and statusUpdatedAt: %v", h.Label, recErr))
	}
	return append(filled(listed, recs, h.Label), unlisted(recs, listed, h.Label, alive)...), unread, nil
}

// filled are the list's entries, each with the keys the list lacks from its
// record: the one of its session id, or of its pid where it names no session.
func filled(listed []Listed, recs []spec.SessionRead, home string) []spec.SessionRead {
	bySession, byPID := map[string]spec.Session{}, map[int]spec.Session{}
	for _, r := range recs {
		if r.Err == nil {
			bySession[r.Record.SessionID] = r.Record
			byPID[r.Record.PID] = r.Record
		}
	}
	reads := make([]spec.SessionRead, 0, len(listed))
	for _, l := range listed {
		rd := l.read(home)
		rec, ok := bySession[l.Record.SessionID]
		if !ok && l.Record.SessionID == "" && l.Record.PID > 0 {
			rec, ok = byPID[l.Record.PID]
		}
		if ok && (rec.PID == rd.Record.PID || rd.Record.PID == 0) {
			// The record fills the keys the list lacks, and only those:
			// where the two disagree, the list is the newer word.
			rd.Record.ProcStart = rec.ProcStart
			// The time is of the record's status: under a listed idle that
			// the record does not say, it would date an idle that never was.
			if rd.Record.Status != spec.StatusIdle || rec.Status == spec.StatusIdle {
				rd.Record.StatusUpdatedAt = rec.StatusUpdatedAt
			}
			rd.Record.Version = rec.Version
			rd.Record.RemoteLink = rec.RemoteLink
		}
		reads = append(reads, rd)
	}
	return reads
}

// unlisted are the record files the list could not have read, a torn one
// or one that does not read, whose process may still run: Claude's own list
// leaves such a session out, and a session left out reads as gone.
// A record that read whole and is not listed has ended, as the list
// says.
func unlisted(recs []spec.SessionRead, listed []Listed, home string, alive spec.Liveness) []spec.SessionRead {
	named := map[int]bool{}
	for _, l := range listed {
		named[l.Record.PID] = true
	}
	var out []spec.SessionRead
	for _, r := range recs {
		if (r.Err == nil && !r.Torn) || r.PID() <= 0 || named[r.PID()] {
			continue
		}
		if alive != nil && alive(r.PID(), r.Record.ProcStart) == spec.No {
			continue
		}
		r.Home = home
		out = append(out, r)
	}
	return out
}

// dedupe keeps one reading per session id: the freshest by statusUpdatedAt,
// then startedAt, then the list over a record, with the other homes it was
// seen in named in Also, and the records of other processes with its id in
// Procs. A session cswap moved, or a profile that shares the
// default home's folders, is one session. A reading with no session id is
// kept as it is.
func dedupe(reads []spec.SessionRead) []spec.SessionRead {
	bySession := map[string]int{}
	var out []spec.SessionRead
	for _, rd := range reads {
		id := rd.Record.SessionID
		if id == "" || rd.Err != nil {
			out = append(out, rd)
			continue
		}
		i, seen := bySession[id]
		if !seen {
			bySession[id] = len(out)
			out = append(out, rd)
			continue
		}
		kept := out[i]
		winner, loser := kept, rd
		if fresher(rd, kept) {
			winner, loser = rd, kept
		}
		winner.Also = appendHome(winner.Also, loser.Home)
		winner.Also = append(winner.Also, loser.Also...)
		// Another pid is another process, not the same session seen in
		// another home: a second claude resumed the conversation.
		for _, r := range slices.Concat(loser.Procs, []spec.Session{loser.Record}) {
			if r.PID > 0 && r.PID != winner.Record.PID && !slices.ContainsFunc(winner.Procs, func(o spec.Session) bool { return o.PID == r.PID }) {
				winner.Procs = append(winner.Procs, r)
			}
		}
		out[i] = winner
	}
	for i := range out {
		slices.Sort(out[i].Also)
		out[i].Also = slices.Compact(out[i].Also)
	}
	slices.SortStableFunc(out, func(a, b spec.SessionRead) int {
		return cmp.Or(strings.Compare(a.Home, b.Home), strings.Compare(a.Path, b.Path), cmp.Compare(a.Record.PID, b.Record.PID))
	})
	return out
}

func appendHome(also []string, home string) []string {
	if home == "" {
		return also
	}
	return append(also, home)
}

func fresher(a, b spec.SessionRead) bool {
	if c := cmp.Compare(a.Record.StatusUpdatedAt, b.Record.StatusUpdatedAt); c != 0 {
		return c > 0
	}
	if c := cmp.Compare(a.Record.StartedAt, b.Record.StartedAt); c != 0 {
		return c > 0
	}
	return a.Source == spec.SourceList && b.Source != spec.SourceList
}

// HomesOf are the homes accounts found, as the list reads them, and an
// unread line for each that could not be read: it is listed as unread,
// never skipped.
func HomesOf(found []spec.ConfigHome) (homes []Home, unread []string) {
	for _, h := range found {
		if h.Err != nil {
			unread = append(unread, fmt.Sprintf("%s: the config home could not be read: %s", h.Label, redact.Pathless(h.Err)))
			continue
		}
		homes = append(homes, Home{Label: h.Label, Dir: h.Dir, Default: h.Default})
	}
	return homes, unread
}
