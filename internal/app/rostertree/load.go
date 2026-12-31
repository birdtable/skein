// Package rostertree reads the files that hold an agent's settings, one per
// context, into the one tree domain/roster resolves them from.
//
//	machine.toml  [defaults]   this machine's limits and denies (XDG config dir)
//	skein.toml    [defaults]   the project's: every agent in it
//	kinds/<kind>.toml          one kind of agent
//	agents/<name>.toml         one agent's exceptions
//
// Beside each sits an optional Markdown file of instructions: machine.md,
// skein.md, kinds/<kind>.md, agents/<name>.md. It reads and changes nothing.
package rostertree

// The reading half: every file of a project's config off the disk, once
// each, into the Docs the roster's BuildTree makes a tree of. No rule is here.

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	domainroster "github.com/birdtable/skein/internal/domain/roster"
	rosterread "github.com/birdtable/skein/internal/facts/roster/read"
	"github.com/birdtable/skein/internal/kernel/fingerprint"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

const (
	extMD   = ".md"
	extTOML = ".toml"
)

// The instruction files beside machine.toml and skein.toml.
const (
	MachineMD = "machine.md"
	ProjectMD = "skein.md"
)

// machineShow is machine.toml as a person reads it.
const machineShow = "machine.toml"

// MaxFile is the most of any one config file read: a person's file of a
// few dozen lines, as machine.toml's reader holds it.
const MaxFile = 1 << 20

// Paths are the two files a tree starts from.
type Paths struct {
	Roster string // skein.toml
	// Machine is machine.toml, "" for none. A path where no file is is
	// none too: a machine with no machine.toml has no machine level.
	Machine string
	// Source is the roster as a plan would write it, read in place of the
	// file at Roster, which names it: nil reads the file (team, remove).
	Source []byte
	// Dirs is skein's folders: machine.toml's [clones] for LoadRoster,
	// and the stored configs in the state folder.
	Dirs paths.Dirs
}

// Load reads and checks every file of the tree. Every problem is returned,
// each with its file and line, never the defaults in its place. Each call
// reads the files again and hands back a tree of its own, which the caller
// may change; LoadKept hands back one shared tree.
func Load(p Paths) (*domainroster.Tree, error) {
	d, err := read(p)
	if err != nil {
		return nil, err
	}
	return domainroster.BuildTree(d)
}

// read is readThrough by a reader of its own.
func read(p Paths) (domainroster.Docs, error) {
	files, err := oneLoad()
	if err != nil {
		return domainroster.Docs{}, err
	}
	return readThrough(files, p)
}

// readThrough is every file p's tree is built from, read through files, the
// reader of this one load, with the print of every path read or looked for,
// taken as the read ends. A file's own error is in its place; the error is
// the roster's, with which nothing else can be judged.
func readThrough(files spec.ConfigFiles, p Paths) (d domainroster.Docs, err error) {
	began := time.Now()
	r := reader{files}
	// every path known before the read; the files it then finds in the listed
	// folders move those folders when they go
	before := fingerprint.Begin(files.Stat, began, watched(p, domainroster.Docs{Dir: filepath.Dir(p.Roster)}))
	d = domainroster.Docs{Dir: filepath.Dir(p.Roster), Dirs: p.Dirs}
	if p.Source != nil {
		d.Roster, err = parseRoster(files, p.Roster, p.Source)
	} else {
		d.Roster, _, err = loadRoster(files, p.Dirs, p.Roster)
	}
	if err != nil {
		return domainroster.Docs{}, err
	}
	for _, name := range files.Starters() {
		d.Starters = append(d.Starters, r.starter(name))
	}
	r.machine(&d, p.Machine)
	d.Project = domainroster.File{Path: p.Roster, Show: filepath.Base(p.Roster), Level: domainroster.LevelProject}
	if p.Source != nil {
		r.parse(&d.Project, p.Source, capped(d.Project.Show, int64(len(p.Source))))
	} else {
		r.file(&d.Project)
	}
	d.ProjectCard = r.cardAt(domainroster.LevelProject, ProjectMD, filepath.Join(d.Dir, ProjectMD))
	d.Kinds = r.folder(d.Dir, domainroster.KindsDir, domainroster.LevelKind)
	d.Agents = r.folder(d.Dir, domainroster.AgentsDir, domainroster.LevelAgent)
	d.Cards = map[string]domainroster.Card{}
	for _, a := range d.Roster.Agents {
		if a.Card != "" {
			path := filepath.Join(d.Dir, a.Card)
			before.Add(path) // its folder may be one the tree never lists
			d.Cards[a.Name] = r.card(domainroster.LevelAgent, a.Card, path)
		}
	}
	d.Print = before.Take(watched(p, d))
	return d, nil
}

// reader reads config files into values through the wired reader.
type reader struct{ spec.ConfigFiles }

// machine reads machine.toml at path into d, with the machine.md beside it:
// neither where the file is not there.
func (r reader) machine(d *domainroster.Docs, path string) {
	if path == "" {
		return
	}
	c, err := readMachine(r.ConfigFiles, path)
	if errors.Is(err, spec.ErrNoMachineFile) {
		return
	}
	if err == nil {
		err = c.FloorsFit(r.Derive)
	}
	f := &domainroster.File{Path: path, Show: machineShow, Level: domainroster.LevelMachine, Err: err}
	d.MachineFile = f
	if err != nil {
		return
	}
	d.Machine = &c
	r.file(f)
	d.MachineCard = r.cardAt(domainroster.LevelMachine, MachineMD, filepath.Join(filepath.Dir(path), MachineMD))
}

// file reads f from its path.
func (r reader) file(f *domainroster.File) {
	st, err := os.Stat(f.Path)
	if err == nil {
		err = capped(f.Show, st.Size())
	}
	var b []byte
	if err == nil {
		b, err = r.Read(f.Path, MaxFile)
	}
	r.parse(f, b, err)
}

// parse makes b, f's bytes, its keys and their lines, or keeps err.
func (r reader) parse(f *domainroster.File, b []byte, err error) {
	if err != nil {
		f.Err = err
		return
	}
	f.Raw, f.Keys = b, map[string]any{}
	keys, err := rosterread.Tree(f.Show, b)
	if err != nil {
		f.Err = err
		return
	}
	maps.Copy(f.Keys, keys)
	f.Lines, f.Tables = r.KeyLines(b), r.TableLines(b)
}

// starter is the starter kind called name, built into the binary.
func (r reader) starter(name string) domainroster.File {
	f := domainroster.File{Show: starterShow(name), Level: domainroster.LevelKind, Name: name, Starter: true}
	b, _ := r.Starter(name) // its name is one Starters gave
	r.parse(&f, b, nil)
	if f.Err != nil {
		f.Err = fmt.Errorf("the starter kind %s does not read, which is a bug in skein: %w", name, f.Err)
	}
	return f
}

// folder is what the roster repo's folder dir holds, by name: each .toml and
// each .md. Anything else there is not skein's.
func (r reader) folder(root, dir string, level domainroster.Level) []domainroster.Pair {
	files, err := r.List(filepath.Join(root, dir))
	if err != nil {
		return nil
	}
	by := map[string]*domainroster.Pair{}
	for _, file := range files {
		ext := filepath.Ext(file)
		if ext != extTOML && ext != extMD {
			continue
		}
		name := strings.TrimSuffix(file, ext)
		p := by[name]
		if p == nil {
			p = &domainroster.Pair{Name: name}
			by[name] = p
		}
		path, show := filepath.Join(root, dir, file), dir+"/"+file
		if ext == extMD {
			c := r.card(level, show, path)
			p.Card = &c
			continue
		}
		p.File = &domainroster.File{Path: path, Show: show, Level: level, Name: name}
		r.file(p.File)
	}
	out := make([]domainroster.Pair, 0, len(by))
	for _, name := range slices.Sorted(maps.Keys(by)) {
		out = append(out, *by[name])
	}
	return out
}

// cardAt is the instruction file at path, nil where none is there.
func (r reader) cardAt(level domainroster.Level, show, path string) *domainroster.Card {
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	c := r.card(level, show, path)
	return &c
}

// card is the instruction file at path with its contents' digest, Unread
// where it can't be read.
func (r reader) card(level domainroster.Level, show, path string) domainroster.Card {
	c := domainroster.Card{Level: level.String(), Path: show, File: path}
	b, err := r.Read(path, MaxFile)
	if err != nil {
		c.Unread = true
		return c
	}
	sum := sha256.Sum256(b)
	c.Digest, c.Bytes = hex.EncodeToString(sum[:]), len(b)
	return c
}

// capped is why a file of size bytes is not read, nil when it is.
func capped(show string, size int64) error {
	if size > MaxFile {
		return fmt.Errorf("%s: %d bytes, more than the %d a config file may hold", show, size, MaxFile)
	}
	return nil
}

// watched is every path the read of d from p read or looked for: each file
// it read, each instruction file beside them, machine.toml where it is and
// where LoadRoster reads its clones from and the machine.md beside it, there
// or not, and the roster's folders, whose listing it read or in which it
// looked for a file, so a file added or taken away there is a change.
func watched(p Paths, d domainroster.Docs) []string {
	var out, cards []string
	if d.MachineFile != nil {
		out = append(out, d.MachineFile.Path)
	}
	for _, c := range []*domainroster.Card{d.MachineCard, d.ProjectCard} {
		if c != nil {
			cards = append(cards, c.File)
		}
	}
	for _, e := range slices.Concat(d.Kinds, d.Agents) {
		if e.File != nil {
			out = append(out, e.File.Path)
		}
		if e.Card != nil {
			cards = append(cards, e.Card.File)
		}
	}
	for _, a := range slices.Sorted(maps.Keys(d.Cards)) {
		cards = append(cards, d.Cards[a].File)
	}
	out = append(out, p.Roster, d.Dir, filepath.Join(d.Dir, domainroster.KindsDir), filepath.Join(d.Dir, domainroster.AgentsDir))
	out = append(out, cards...)
	// the two files by name, never their folder: on Windows it holds skein's
	// state, cache and plugins too, so skein's own writes would move it
	if p.Machine != "" {
		out = append(out, p.Machine, filepath.Join(filepath.Dir(p.Machine), MachineMD))
	}
	if p.Dirs.Config != "" {
		out = append(out, filepath.Join(p.Dirs.Config, "machine.toml"))
	}
	return out
}
