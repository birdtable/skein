package read

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/tomllines"
)

// kindName is the rule a kind's file name keeps, config's: lower case
// letters, digits and -, a letter first, at most 40.
var kindName = regexp.MustCompile(`^[a-z][a-z0-9-]{0,39}$`)

// Files are every file of one project's roster, read and not merged:
// skein.toml's Doc, each kind's and each agent's, and the .md files beside
// them. Merging the levels is config's.
type Files struct {
	// Docs are skein.toml's, then each kind's by name, then each agent's by
	// name. A kind or an agent with only a .md has no Doc.
	Docs []spec.Doc
	// MD are the instruction files that are there, in the same order:
	// skein.md, then kinds/<kind>.md, then agents/<name>.md.
	MD []string
}

// ProjectFiles reads the project p names. A kinds/ file whose name breaks
// the name rule is a finding, and is not read. A file that cannot be read
// or parsed is an error naming it, and the rest are still read; a missing
// kinds/ or agents/ folder holds nothing.
func ProjectFiles(p Paths) (Files, []Finding, error) {
	var (
		out   Files
		finds []Finding
		errs  []error
	)
	dir := filepath.Dir(p.Roster)
	doc, err := roster(p)
	if err != nil {
		errs = append(errs, err)
	} else {
		out.Docs = append(out.Docs, doc)
	}
	if md := filepath.Join(dir, ProjectMD); isFile(md) {
		out.MD = append(out.MD, md)
	}
	for _, f := range []struct{ dir, level string }{{KindsDir, Kind}, {AgentsDir, Agent}} {
		es, err := entries(filepath.Join(dir, f.dir))
		if err != nil {
			errs = append(errs, err)
			continue
		}
		for _, e := range es {
			path := filepath.Join(dir, f.dir, e.name+e.ext)
			if f.level == Kind && !kindName.MatchString(e.name) {
				finds = append(finds, Finding{At: Source{Level: Kind, File: f.dir + "/" + e.name + e.ext}, Level: Kind,
					Text: fmt.Sprintf("%q is not a kind's name: lower case letters, digits and -", e.name)})
				continue
			}
			if e.ext == extMD {
				out.MD = append(out.MD, path)
				continue
			}
			doc, err := File(path, f.level)
			if err != nil {
				errs = append(errs, err)
				continue
			}
			out.Docs = append(out.Docs, doc)
		}
	}
	return out, finds, errors.Join(errs...)
}

// roster is skein.toml's Doc: p.Source's bytes where it holds the roster a
// plan would write, else the file.
func roster(p Paths) (spec.Doc, error) {
	if p.Source == nil {
		return File(p.Roster, Project)
	}
	if len(p.Source) > MaxFile {
		return spec.Doc{Path: p.Roster, Level: Project}, fmt.Errorf("%s: %d bytes, more than the %d a config file may hold", p.Roster, len(p.Source), MaxFile)
	}
	return tomllines.Doc(p.Roster, Project, p.Source)
}

type entry struct{ name, ext string }

// entries are the .toml and .md files in dir, by name, a name's .toml
// before its .md. A folder that is not there holds none.
func entries(dir string) ([]entry, error) {
	des, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []entry
	for _, de := range des {
		ext := filepath.Ext(de.Name())
		if de.IsDir() || (ext != extTOML && ext != extMD) {
			continue
		}
		out = append(out, entry{strings.TrimSuffix(de.Name(), ext), ext})
	}
	slices.SortStableFunc(out, func(a, b entry) int {
		if c := strings.Compare(a.name, b.name); c != 0 {
			return c
		}
		return strings.Compare(b.ext, a.ext) // .toml before .md
	})
	return out, nil
}

// isFile is whether path is a file that is there.
func isFile(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}
