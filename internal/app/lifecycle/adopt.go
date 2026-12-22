package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// StatusExited is the status adopt names for a session the runtime's list
// no longer holds and its records still do: an interactive session that has
// exited, whose conversation is on disk (G-119).
const StatusExited = "exited"

// Names is whether key is the session id, background short id or name of a
// session in reads that read.
func Names(reads []spec.SessionRead, key string) bool {
	for _, rd := range reads {
		r := rd.Record
		if rd.Err == nil && key != "" && (r.SessionID == key || r.ShortID == key || r.Name == key) {
			return true
		}
	}
	return false
}

// AdoptExited is the session key names that has exited, from the session
// records of every home in homes, read through the runtime's own reader
// (R10), which live, the runtime's list, does not hold (Exited). It finds
// none, and no error, where unread names a home the list could not be read
// in or the list names key: the list's own search answers then. The error,
// with the ending it takes, is a name more than one exited session had
// (usage), or a home whose records could not be read, since the session
// may have exited in it (R5).
func AdoptExited(ctx context.Context, homes []spec.Home, live []spec.SessionRead, unread []string, key string) (spec.SessionRead, string, error) {
	if len(unread) > 0 || Names(live, key) {
		return spec.SessionRead{}, "", nil
	}
	files, err := spec.WiredSessionFiles()
	if err != nil {
		return spec.SessionRead{}, ending.Failed, err
	}
	var recs []spec.SessionRead
	for _, h := range homes {
		got, err := files.Records(ctx, filepath.Join(h.Dir, "sessions"))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			unread = append(unread, fmt.Sprintf("%s: %v", h.Label, err))
			continue
		}
		for i := range got {
			got[i].Home = h.Label
		}
		recs = append(recs, got...)
	}
	if len(unread) > 0 {
		return spec.SessionRead{}, ending.Failed, fmt.Errorf("no session %s in the runtime's list, and the session records could not be read, so it may have exited in one (R5): %s", key, strings.Join(unread, "; "))
	}
	ex := Exited(live, recs, key)
	switch len(ex) {
	case 0:
		return spec.SessionRead{}, "", nil
	case 1:
		return ex[0], "", nil
	}
	var ids []string
	for _, rd := range ex {
		ids = append(ids, rd.Record.SessionID+" in "+rd.Record.Cwd)
	}
	return spec.SessionRead{}, ending.Usage, fmt.Errorf("%s is %d sessions that have exited: %s. Give its session id", key, len(ex), strings.Join(ids, "; "))
}

// Exited are the sessions key names, by id or name, among records (the
// session record files of every config home, read through the runtime) that
// live (the runtime's own list) does not hold: the sessions adopt finds
// when the list has none, since the runtime's list leaves out an
// interactive session once it exits (G-119, R5's second source). Each is
// one per session id, the record written last, with its status
// StatusExited, its source the record, and no pid: its process ended, and
// a later one may take the pid. A record that did not read, or
// names no session id or folder, is no conversation to resume and is left
// out; a session the list holds is the list's to find, live.
func Exited(live, records []spec.SessionRead, key string) []spec.SessionRead {
	if key == "" {
		return nil
	}
	listed := map[string]bool{}
	for _, rd := range live {
		if rd.Record.SessionID != "" {
			listed[rd.Record.SessionID] = true
		}
	}
	var out []spec.SessionRead
	at := map[string]int{}
	for _, rd := range records {
		r := rd.Record
		if rd.Err != nil || r.SessionID == "" || r.Cwd == "" || listed[r.SessionID] || (r.SessionID != key && r.Name != key) {
			continue
		}
		rd.Source, rd.Record.Status = spec.SourceRecord, StatusExited
		rd.Record.PID, rd.Record.ProcStart = 0, ""
		if i, seen := at[r.SessionID]; seen {
			if r.StatusUpdatedAt > out[i].Record.StatusUpdatedAt {
				out[i] = rd
			}
			continue
		}
		at[r.SessionID] = len(out)
		out = append(out, rd)
	}
	return out
}

// IsExited is whether rd is a session Exited found in the records.
func IsExited(rd spec.SessionRead) bool {
	return rd.Source == spec.SourceRecord && rd.Record.Status == StatusExited
}

// Owner is the agent other than as that holds rd's session, "" for none:
// for a live session the agent cands match it to among reads, where a
// session in a bound agent's folder is not that agent's; for an exited one,
// which no live reading matches, the agent whose binding names it (R2).
func Owner(rd spec.SessionRead, as string, reads []spec.SessionRead, cands []contract.Candidate) string {
	if IsExited(rd) {
		for _, c := range cands {
			if c.Agent != as && c.Binding != nil && c.Binding.SessionID == rd.Record.SessionID {
				return c.Agent
			}
		}
		return ""
	}
	for agent, rds := range observe.Match(reads, cands).Found {
		for _, x := range rds {
			if agent != as && x.Path == rd.Path && x.Record.SessionID == rd.Record.SessionID && x.Home == rd.Home {
				return agent
			}
		}
	}
	return ""
}

// BoundLive is the live session in reads that b, agent's binding, names,
// and whether there is one.
func BoundLive(b state.Binding, agent string, reads []spec.SessionRead) (spec.SessionRead, bool) {
	one := []contract.Candidate{{Agent: agent, Binding: &b}}
	for _, rd := range reads {
		if rd.Err != nil {
			continue
		}
		if got, _ := state.Match(rd, "", one, nil); got != "" {
			return rd, true
		}
	}
	return spec.SessionRead{}, false
}
