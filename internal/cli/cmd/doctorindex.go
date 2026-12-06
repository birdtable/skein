package cmd

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"time"

	"github.com/birdtable/skein/internal/adapters/gitread"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/facts/runlog"
	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/index"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/registry"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
	"github.com/birdtable/skein/internal/view/read"
)

// DoctorIndex is the derived index as doctor reads it:
// how far it is behind the transcripts on the machine, or why it could not
// be opened, in which case every reader parses transcripts whole (R9).
type DoctorIndex struct {
	// File is this skein's index in the index's folder, named by its
	// schema, and Others those other skeins keep beside it.
	File   string       `json:"file"`
	Others []IndexOther `json:"others,omitempty"`
	Unread string       `json:"unread,omitempty"`
	// Files are the transcripts it holds and Behind what was written to
	// them since; Unindexed are those no reader has asked it for yet, of
	// UnindexedBytes; Swept those it holds that Claude's cleanup took.
	Files          int        `json:"files"`
	Behind         int64      `json:"behind_bytes"`
	Unindexed      int        `json:"unindexed"`
	UnindexedBytes int64      `json:"unindexed_bytes"`
	Swept          int        `json:"swept"`
	LastRead       *time.Time `json:"last_read,omitempty"`
	// Health is what this doctor's own reads of it could not do.
	Health *IndexHealth `json:"health,omitempty"`
}

// IndexOther is an index another skein keeps beside this one's.
type IndexOther struct {
	Name    string    `json:"name"`
	Version string    `json:"version,omitempty"`
	Bytes   int64     `json:"bytes"`
	Written time.Time `json:"written"`
	// Due is unwritten past the index's keep: the next upkeep removes it,
	// unless its own skein holds its lock then.
	Due bool `json:"due"`
}

// IndexHealth is index.Health, by class.
type IndexHealth struct {
	Locked  int    `json:"locked"`
	Busy    int    `json:"busy"`
	Corrupt int    `json:"corrupt"`
	Schema  int    `json:"schema"`
	IO      int    `json:"io"`
	Failed  int    `json:"failed"`
	Last    string `json:"last,omitempty"`
}

// openIndex is the index under dirs' state folder. A seam for the tests.
var openIndex = func(dirs paths.Dirs) (*index.Index, error) { //nolint:gochecknoglobals // the tests' seam
	d, err := index.Dir(dirs)
	if err != nil {
		return nil, err
	}
	return read.OpenIndexAt(context.Background(), d)
}

// homeDirs are the folders of the machine's Claude config homes.
func homeDirs(homes []spec.Home) []string {
	out := make([]string, 0, len(homes))
	for _, h := range homes {
		out = append(out, h.Dir)
	}
	return out
}

// readIndex is the index under dirs' state folder: its lag behind the
// transcripts under homes, and the indexes other skeins keep beside it.
func readIndex(ctx context.Context, dirs paths.Dirs, homes []spec.Home) DoctorIndex {
	d := readLag(ctx, dirs, homeDirs(homes))
	d.File = index.File
	if dir, err := index.Dir(dirs); err == nil {
		for _, o := range index.Others(ctx, dir, index.DefaultKeepDays, time.Now()) {
			d.Others = append(d.Others, IndexOther(o))
		}
	}
	return d
}

// readLag is the lag of the index under folders' state folder behind the
// transcripts under the config homes' folders dirs.
func readLag(ctx context.Context, folders paths.Dirs, dirs []string) DoctorIndex {
	x, err := openIndex(folders)
	if err != nil {
		return DoctorIndex{Unread: err.Error()}
	}
	defer x.Close()
	var files []index.FileID
	for _, p := range index.Transcripts(dirs) {
		if fi, err := os.Stat(p); err == nil {
			if id, err := index.Stat(fi); err == nil {
				files = append(files, id)
			}
		}
	}
	l, err := x.Read().Lag(ctx, files)
	if err != nil {
		return DoctorIndex{Unread: err.Error()}
	}
	d := DoctorIndex{Files: l.Sources, Behind: l.BehindBytes, Unindexed: l.Unindexed, UnindexedBytes: l.UnindexedBytes, Swept: l.Gone}
	if !l.LastRead.IsZero() {
		d.LastRead = &l.LastRead
	}
	if h := x.Health(); h.Locked+h.Busy+h.Corrupt+h.Schema+h.IO+h.Failed > 0 {
		d.Health = &IndexHealth{Locked: h.Locked, Busy: h.Busy, Corrupt: h.Corrupt, Schema: h.Schema, IO: h.IO, Failed: h.Failed}
		if h.Last != nil {
			d.Health.Last = h.Last.Error()
		}
	}
	return d
}

func printIndex(d DoctorIndex) {
	defer printOthers(d.Others)
	if d.Unread != "" {
		con.Log("%s %s", con.Column("index", 14), con.Bad("not read, so transcripts are read whole: "+d.Unread))
		return
	}
	last := "never written"
	if d.LastRead != nil {
		last = "last written " + d.LastRead.Local().Format("2006-01-02 15:04")
	}
	con.Log("%s %s, %s behind; %s not asked for yet (%s), %s", con.Column("index", 14), plural(d.Files, "transcript", "transcripts"), sizeOf(d.Behind),
		plural(d.Unindexed, "other", "others"), sizeOf(d.UnindexedBytes), con.Note(last))
	if h := d.Health; h != nil {
		con.Log("%s %s", con.Column("", 14), con.Bad(fmt.Sprintf("this read: %d locked, %d busy, %d damaged, %d of another schema, %d unreadable, %d failed; last: %s",
			h.Locked, h.Busy, h.Corrupt, h.Schema, h.IO, h.Failed, h.Last)))
	}
}

// printOthers says the indexes other skeins keep beside this one's: each
// is the disk one version costs, and its own skein's to read.
func printOthers(others []IndexOther) {
	for _, o := range others {
		v := "of a version not read"
		if o.Version != "" {
			v = "version " + o.Version
		}
		whose := "another skein's, kept for it"
		if o.Due {
			whose = fmt.Sprintf("unwritten past %d days: the next upkeep removes it, unless its skein holds its lock then", index.DefaultKeepDays)
		}
		con.Log("%s %s", con.Column("", 14), con.Note(fmt.Sprintf("%s, %s, %s, last written %s: %s", o.Name, v, sizeOf(o.Bytes), o.Written.Local().Format("2006-01-02 15:04"), whose)))
	}
}

// RebuildIndex is doctor --rebuild-index: the index emptied and every transcript on the
// machine read into it again, only read: the index is skein's, and deleting it loses nothing.
// A dry run says what it would read; nothing changes without --apply (R1). No commit is a
// failure only where a transcript was read: an empty machine's empty index is a rebuild.
func RebuildIndex() int {
	dirs, code := ReadFolders() // the run's folders, read once here at its start (#3455)
	if code != 0 {
		return code
	}
	_, homes, _, err := machineHomes(dirs)
	if err != nil {
		return ending.As(ending.Failed, ui.Die("could not read the config homes: %v", err))
	}
	paths := index.Transcripts(homeDirs(homes))
	con.Change("rebuild the index  empty it, and read %s, the ledger, the run logs and the hook events into it again", plural(len(paths), "transcript", "transcripts"))
	if con.DryRun() {
		return ui.End(ui.NeedsYou("dry run, nothing changed", applyLine(names.Expand(names.Tool+" {doctor} --rebuild-index --apply"))))
	}
	x, err := openIndex(dirs)
	if err != nil {
		return ending.As(ending.Failed, ui.Die("could not open the index: %v", err))
	}
	defer x.Close()
	ctx := context.Background()
	if err := x.Rebuild(ctx); err != nil {
		return ending.As(ending.Refused, ui.End(ui.Refused("the index was not emptied: "+err.Error())))
	}
	unread, parsed := read.Feed(x.Feeder(), paths)
	read := "the ledger read"
	if path, err := ledger.Path(dirs); err != nil {
		read = "the ledger not read: " + err.Error()
	} else if err := ledger.Feed(ctx, x.Feeder(), path); err != nil {
		read = "the ledger not read: " + err.Error()
	}
	logs := rebuildRunLogs(ctx, dirs, x.Feeder())
	events := rebuildSpools(ctx, dirs, x.Feeder())
	x.Flush()
	if h := x.Health(); h.Locked+h.Busy+h.Failed+h.Corrupt+h.IO+h.Full > 0 || h.Commits == 0 && len(paths) > unread {
		return ending.As(ending.Failed, ui.Die("the index did not take the rebuild: %d commits, %d left to another skein holding its lock, %d failed; last: %v",
			h.Commits, h.Locked+h.Busy, h.Failed+h.Corrupt+h.IO+h.Full, h.Last))
	}
	return ui.End(ui.Done(fmt.Sprintf("rebuilt the index: %s, %s read, %d not read; %s", plural(len(paths)-unread, "transcript", "transcripts"), sizeOf(parsed), unread, read+"; "+logs+"; "+events)))
}

// rebuildSpools feeds every registered project's hook events, the days the
// index keeps, to store, and says how many projects' it read.
func rebuildSpools(ctx context.Context, d paths.Dirs, store spool.Store) string {
	ps, err := registry.Projects(d)
	if err != nil {
		return "the hook events not read: " + err.Error()
	}
	read := 0
	var first error
	since := time.Now().Add(-index.EventsKeep)
	for _, p := range ps {
		if p.Formation == nil {
			continue
		}
		dir, err := spool.Dir(d, p.Formation.Project)
		if err == nil {
			err = spool.Feed(ctx, store, dir, since)
		}
		if err != nil {
			first = cmp.Or(first, err)
			continue
		}
		read++
	}
	if first != nil {
		return fmt.Sprintf("the hook events of %s read, not all: %v", plural(read, "project", "projects"), first)
	}
	return "the hook events of " + plural(read, "project", "projects") + " read"
}

// rebuildRunLogs feeds every registered project's run logs to store, and
// says how many places it read them from.
func rebuildRunLogs(ctx context.Context, d paths.Dirs, store runlog.Store) string {
	ps, err := registry.Projects(d)
	if err != nil {
		return "the run logs not read: " + err.Error()
	}
	var places, read int
	var first error
	for _, p := range ps {
		if p.Formation == nil {
			continue
		}
		for _, l := range p.Formation.RunLogs() {
			places++
			src, err := runlog.SourceWith(d, gitread.DefaultBranch{})(p.Formation, l.Runs)
			if ix, ok := src.(runlog.Indexed); err == nil && ok {
				err = runlog.FeedLogs(ctx, store, ix, runlog.ReadingOf(p.Formation, l.Repo))
			}
			if _, stale := runlog.StaleOf(err); err != nil && !stale {
				first = cmp.Or(first, fmt.Errorf("%s: %w", l.Repo, err))
				continue
			}
			read++
		}
	}
	if first != nil {
		return fmt.Sprintf("the run logs read from %d of %d places; %v", read, places, first)
	}
	return "the run logs read from " + plural(places, "place", "places")
}
