// Package factfake is fleets' records in memory, spec.FactRows, for tests.
package factfake

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"

	transcriptfact "github.com/birdtable/skein/internal/kernel/fact"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// FactRows is fleets' records in memory, spec.FactRows: each file a
// fleet holds, where, its checkpoint, and the facts it gave, its Past
// their fold. Safe for concurrent use; its zero value holds nothing.
// Puts counts the PutFacts calls of each fleet.
type FactRows struct {
	mu    sync.Mutex
	files map[string]map[fileKey]*heldFile
	Puts  map[string]int
}

var _ spec.FactRows = (*FactRows)(nil)

type fileKey struct {
	machine  string
	dev, ino uint64
}

type heldFile struct {
	id     transcriptfact.FileID
	path   string
	offset int64
	state  []byte
	format int
	facts  transcriptfact.Facts
}

var errNoFleet = errors.New("a put or a read names no fleet")

// FactsHeld is spec.FactRows'.
func (f *FactRows) FactsHeld(_ context.Context, project string, id transcriptfact.FileID, read spec.FactRead) (transcriptfact.Held, bool, error) {
	if project == "" {
		return transcriptfact.Held{}, false, errNoFleet
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	h := f.files[project][keyOf(id)]
	if h == nil || !id.Matches(h.id.HeadLen, h.id.HeadSum[:]) || h.offset > id.Size || h.state == nil || h.format != read.Format {
		return transcriptfact.Held{}, false, nil
	}
	if read.AsksWhereOnly() {
		return transcriptfact.Held{Offset: h.offset}, true, nil
	}
	held := transcriptfact.Held{State: h.state, Offset: h.offset}
	if id.Kind == "" || id.Kind == transcriptfact.SourceTranscript {
		held.Past = transcriptfact.Fold(h.facts, read.Steps, read.Messages)
	}
	return held, true, nil
}

// PutFacts is spec.FactRows': a note keeps only its facts from where the
// file is held, so the same note put again changes nothing.
func (f *FactRows) PutFacts(_ context.Context, project string, notes []spec.FactNote, sweeps []spec.FactSweep) (spec.FactRound, error) {
	if project == "" {
		return spec.FactRound{}, errNoFleet
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.files == nil {
		f.files, f.Puts = map[string]map[fileKey]*heldFile{}, map[string]int{}
	}
	f.Puts[project]++
	files := f.files[project]
	if files == nil {
		files = map[fileKey]*heldFile{}
		f.files[project] = files
	}
	for _, s := range sweeps {
		seen := map[fileKey]bool{}
		for _, id := range s.Seen {
			seen[keyOf(id)] = true
		}
		for k, h := range files {
			if k.machine == s.Machine && !seen[k] && under(h.path, s.Under) {
				delete(files, k)
			}
		}
	}
	var round spec.FactRound
	for _, n := range notes {
		k := keyOf(n.ID)
		h := files[k]
		if h == nil || !n.ID.Matches(h.id.HeadLen, h.id.HeadSum[:]) {
			h = &heldFile{id: n.ID}
			files[k] = h
		}
		switch {
		case n.From > h.offset:
			round.Refused = append(round.Refused, spec.FactRefused{ID: n.ID, At: h.offset})
			continue
		case h.offset >= n.To && h.offset > 0:
		default:
			_, after := n.Facts.Cut(h.offset)
			after.Sessions = n.Facts.Sessions // a session names no line: Cut keeps it before
			h.path, h.offset, h.state, h.format, h.facts = n.Path, n.To, n.State, n.Format, h.facts.And(after)
		}
		round.Written = append(round.Written, n.ID)
	}
	return round, nil
}

func keyOf(id transcriptfact.FileID) fileKey { return fileKey{id.Machine, id.Dev, id.Ino} }

func under(path string, folders []string) bool {
	if path == "" {
		return false // a source with no path is under no folder
	}
	path = filepath.Clean(path)
	for _, d := range folders {
		d = filepath.Clean(d)
		if path == d || strings.HasPrefix(path, d+string(filepath.Separator)) {
			return true
		}
	}
	return false
}
