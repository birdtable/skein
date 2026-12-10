package cmd

// The settings warnings the app counts on a fleet's overview, and which of
// them a person has been shown. Nothing else writes the seen file.

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/birdtable/go-files/write"

	"github.com/birdtable/skein/internal/config"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/machine"
	"github.com/birdtable/skein/internal/surfaces/tui"
)

// seenStore keeps, for each fleet, the warnings a person was shown.
type seenStore interface {
	// Seen is the warnings shown of fleet: none where they can't be read, so
	// every warning then counts as new.
	Seen(fleet string) []string
	// Mark records keys as shown of fleet.
	Mark(fleet string, keys []string) error
}

// fileSeen is seenStore in one text file, a line a warning, the fleet then a
// tab then the warning, read fail-open and written whole through a temp file
// and a rename.
type fileSeen struct {
	path string
	mu   sync.Mutex
}

func (s *fileSeen) load() map[string][]string {
	out := map[string][]string{}
	b, err := os.ReadFile(s.path)
	if err != nil {
		return out
	}
	for line := range strings.SplitSeq(string(b), "\n") {
		if fleet, key, ok := strings.Cut(line, "\t"); ok && fleet != "" {
			out[fleet] = append(out[fleet], key)
		}
	}
	return out
}

func (s *fileSeen) Seen(fleet string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.load()[fleet]
}

func (s *fileSeen) Mark(fleet string, keys []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	all := s.load()
	keys = slices.Compact(slices.Sorted(slices.Values(keys)))
	if slices.Equal(all[fleet], keys) {
		return nil
	}
	all[fleet] = keys
	var b strings.Builder
	for _, fleet := range slices.Sorted(maps.Keys(all)) {
		for _, key := range all[fleet] {
			b.WriteString(fleet + "\t" + key + "\n")
		}
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	return write.File(s.path, []byte(b.String()), write.Mode(0o600))
}

// warningKey names a warning without its line, so a line moving does not
// make it new.
func warningKey(w config.Warning) string { return w.File + ": " + w.Msg }

// fleetWarnings fills f's warning counts from the roster file p reads, against what
// store says was shown; keys are the warnings now, for Mark.
func fleetWarnings(d paths.Dirs, file string, store seenStore, f *tui.Fleet) (keys []string) {
	mp, err := machine.ConfigPath(d)
	if err != nil {
		f.WarnWhy = err.Error()
		return nil
	}
	t, err := config.Load(config.Paths{Roster: file, Machine: mp, Dirs: d})
	if err != nil {
		f.WarnWhy = err.Error()
		return nil
	}
	shown := store.Seen(f.Name)
	for _, w := range t.Warnings() {
		k := warningKey(w)
		keys = append(keys, k)
		if !slices.Contains(shown, k) {
			f.NewWarnings++
		}
	}
	f.Warnings = len(keys)
	return keys
}
