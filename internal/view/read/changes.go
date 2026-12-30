package read

// What changed, for /api/v1/events: the server asks again every few
// seconds, and a signature that moved is a project to read again. A
// signature is the names, sizes and times of the files a shape is built
// from, and stat is all it costs: no file is opened.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"hash"
	"os"
	"path/filepath"
	"sort"
	"time"

	formation "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Signatures are home's and each served project's, as they stand now.
func (r *Reader) Signatures() (home string, projects map[string]string) {
	projects = map[string]string{}
	var sessions string
	for _, home := range r.cfg.claudeDirs() {
		sessions += listing(filepath.Join(home, "sessions"), "")
	}
	h := sha256.New()
	h.Write([]byte(sessions))
	for _, f := range []string{"sequence.json", "cache/usage.json", "settings.json"} {
		stamp(h, filepath.Join(r.cfg.CswapDir, f))
	}
	stamp(h, r.cfg.MachineFile)
	served, err := r.servedNow()
	if err != nil {
		_, _ = fmt.Fprintf(h, "registry:%v", err)
	}
	for _, rp := range served {
		_, _ = fmt.Fprintf(h, "%s=%s;", rp.Name, rp.Status)
		f := formationOf(rp)
		if f == nil {
			continue
		}
		ph := sha256.New()
		ph.Write([]byte(sessions))
		for _, a := range f.Agents {
			dir, err := f.AgentDir(r.dirs(), a)
			if err != nil {
				continue
			}
			for _, home := range r.cfg.claudeDirs() {
				ph.Write([]byte(transcriptStamp(ProjectDir(home, dir))))
			}
		}
		sum := hex.EncodeToString(ph.Sum(nil))
		projects[rp.Name] = sum
		h.Write([]byte(sum))
	}
	return hex.EncodeToString(h.Sum(nil)), projects
}

// transcriptStamp is the sessions' transcripts in the runtime's folder dir, each
// with its size and time, as the wired transcript reader lists them: what
// changes when a session writes.
func transcriptStamp(dir string) string {
	mains, _, err := transcripts([]string{dir})
	if err != nil {
		return dir + ":" + err.Error()
	}
	out := make([]string, 0, len(mains))
	for _, f := range mains {
		out = append(out, fmt.Sprintf("%s:%d:%d", filepath.Base(f.Path), f.Size, f.Mod.UnixNano()))
	}
	return fmt.Sprint(out)
}

// listing is dir's files with suffix, each with its size and time.
func listing(dir, suffix string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return dir + ":" + err.Error()
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() || suffix != "" && filepath.Ext(e.Name()) != suffix {
			continue
		}
		if info, err := e.Info(); err == nil {
			out = append(out, fmt.Sprintf("%s:%d:%d", e.Name(), info.Size(), info.ModTime().UnixNano()))
		}
	}
	sort.Strings(out)
	return fmt.Sprint(out)
}

func stamp(h hash.Hash, path string) {
	if info, err := os.Stat(path); err == nil {
		_, _ = fmt.Fprintf(h, "%s:%d:%d;", path, info.Size(), info.ModTime().UnixNano())
	}
}

// servedNow is served for Signatures, which /api/v1/events asks every few
// seconds per open page: the registry and every roster in it are read
// again only when a stat says one of them, or the state folder, changed
// since the last read.
func (r *Reader) servedNow() ([]spec.OpenedProject[*formation.Formation], error) {
	r.mu.Lock()
	last, lastKey := r.served0, r.servedKey
	r.mu.Unlock()
	if last != nil && lastKey == r.servedStamp(last.projects) {
		return last.projects, last.err
	}
	projects, err := r.served()
	key := r.servedStamp(projects)
	r.mu.Lock()
	r.served0, r.servedKey = &servedRead{projects: projects, err: err}, key
	r.mu.Unlock()
	return projects, err
}

// servedRead is one read of the served projects.
type servedRead struct {
	projects []spec.OpenedProject[*formation.Formation]
	err      error
}

// servedStamp is the stat of what a read of the served projects reads:
// the registry (its rows, as the Engine answers them), the state folder's projects and their spools, and each
// project's roster.
func (r *Reader) servedStamp(projects []spec.OpenedProject[*formation.Formation]) string {
	h := sha256.New()
	r.stampRegistry(h)
	entries, err := os.ReadDir(r.cfg.Dirs.State)
	if err != nil {
		_, _ = fmt.Fprintf(h, "state:%v;", err)
	}
	for _, e := range entries {
		if e.IsDir() {
			_, _ = fmt.Fprintf(h, "%s;", e.Name())
			stamp(h, filepath.Join(r.cfg.Dirs.State, e.Name(), "events"))
		}
	}
	for _, p := range projects {
		_, _ = fmt.Fprintf(h, "%s;", p.File)
		stamp(h, p.File)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// stampRegistry puts the machine's registry of projects into h: each
// project's name, roster and when it was registered, or why they were not
// read, so a registry written since is a change.
func (r *Reader) stampRegistry(h hash.Hash) {
	rows, err := spec.WiredProjectRows(r.cfg.Dirs.State)
	var got []spec.ProjectEntry
	if err == nil {
		ctx, cancel := context.WithTimeout(context.Background(), registryWithin) //nolint:forbidigo // a signature is asked for with no context; bounded by registryWithin
		defer cancel()
		got, err = rows.Projects(ctx)
	}
	if err != nil {
		msg := fmt.Sprintf("registry:%v;", err)
		h.Write([]byte(msg))
		return
	}
	for _, e := range got {
		msg := fmt.Sprintf("registry:%s=%s@%d;", e.Name, e.File, e.Registered.UnixNano())
		h.Write([]byte(msg))
	}
}

// registryWithin is how long a signature waits for the registry.
const registryWithin = 2 * time.Second
