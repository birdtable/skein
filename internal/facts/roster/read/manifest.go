package read

// A template's manifest, template.toml at the root of its folder in the
// templates repo (the templates design), decoded strictly: a key the format does not
// have is refused, named, with the nearest it may have meant, and every
// value is checked, so a fetch by tag is held file by file to what it says
// before anything is written.

import (
	"bytes"
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/kernel/nearest"
	"github.com/pelletier/go-toml/v2"
)

// ManifestFile is the manifest's file name at a template folder's root.
const ManifestFile = "template.toml"

var (
	templateName = regexp.MustCompile(`^[a-z][a-z0-9]*(?:-[a-z0-9]+)*$`)
	semver       = regexp.MustCompile(`^(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)$`)
	sha256Hex    = regexp.MustCompile(`^[0-9a-f]{64}$`)
	// templatePath is where a file of a template may stand: the roster and
	// the README at its root, a kind's or an agent's file, and the cards.
	templatePath = regexp.MustCompile(`^(?:skein\.toml|README\.md|kinds/[a-z0-9-]+\.(?:toml|md)|agents/[a-z0-9-]+\.(?:toml|md)|cards/[a-z0-9-]+\.md)$`)
)

// A Manifest is a template's template.toml.
type Manifest struct {
	// Name is the template's name, the folder it lives in: lower case
	// words joined by hyphens.
	Name string `toml:"name"`
	// Version is the template's own version, X.Y.Z; its tag in the
	// templates repo is <name>/vX.Y.Z.
	Version string `toml:"version"`
	// RequiresSkein is the oldest skein that reads it, ">=X.Y.Z".
	RequiresSkein string `toml:"requires_skein"`
	// Files are every file the template carries but the manifest itself.
	Files []TemplateFile `toml:"files"`
}

// A TemplateFile is one file of a template: its path in the folder and the
// sha256 of its bytes, in lower-case hex.
type TemplateFile struct {
	Path   string `toml:"path"`
	SHA256 string `toml:"sha256"`
}

// TemplateManifest reads b, a template.toml. A key the format does not have
// is refused, named, with the nearest it may have meant; so is a missing or
// malformed value, a file outside the layout, a digest that is not sha256,
// a path twice, and a template with no skein.toml.
func TemplateManifest(b []byte) (Manifest, error) {
	var m Manifest
	err := toml.NewDecoder(bytes.NewReader(b)).DisallowUnknownFields().Decode(&m)
	var missing *toml.StrictMissingError
	var de *toml.DecodeError
	switch {
	case errors.As(err, &missing):
		errs := make([]error, 0, len(missing.Errors))
		for _, e := range missing.Errors {
			k := e.Key()
			msg := strings.Join(k, ".") + " is not a manifest key"
			if s := nearest.Name(k[len(k)-1], nearest.Keys(Manifest{}, k[:len(k)-1])); s != "" {
				msg += ". Did you mean " + s + "?"
			}
			row, _ := e.Position()
			errs = append(errs, fmt.Errorf("%s:%d: %s", ManifestFile, row, msg))
		}
		return Manifest{}, errors.Join(errs...)
	case errors.As(err, &de):
		row, _ := de.Position()
		return Manifest{}, fmt.Errorf("%s:%d: %s", ManifestFile, row, strings.TrimPrefix(de.Error(), "toml: "))
	case err != nil:
		return Manifest{}, fmt.Errorf("%s: %w", ManifestFile, err)
	}
	return m, check(m)
}

// check is every fault of m's values, joined.
func check(m Manifest) error {
	var errs []error
	fault := func(format string, a ...any) { errs = append(errs, fmt.Errorf(ManifestFile+": "+format, a...)) }
	if !templateName.MatchString(m.Name) {
		fault("name %q is not lower-case words joined by hyphens", m.Name)
	}
	if !semver.MatchString(m.Version) {
		fault("version %q is not X.Y.Z", m.Version)
	}
	if v, ok := strings.CutPrefix(m.RequiresSkein, ">="); !ok || !semver.MatchString(v) {
		fault("requires_skein %q is not >=X.Y.Z", m.RequiresSkein)
	}
	var seen []string
	for i, f := range m.Files {
		switch {
		case f.Path != path.Clean(f.Path) || !templatePath.MatchString(f.Path):
			fault("files[%d]: %q is not a place in a template's layout (skein.toml, README.md, kinds/, agents/, cards/)", i, f.Path)
		case slices.Contains(seen, f.Path):
			fault("files[%d]: %s is listed twice", i, f.Path)
		}
		if !sha256Hex.MatchString(f.SHA256) {
			fault("files[%d]: the sha256 of %s is not 64 lower-case hex digits", i, f.Path)
		}
		seen = append(seen, f.Path)
	}
	if !slices.Contains(seen, "skein.toml") {
		fault("the files name no skein.toml: a template is a roster first")
	}
	return errors.Join(errs...)
}
