// Package configrecord is the configuration version a start keeps in an
// agent's config folder (11.3, 12.2 config_versions): config/<id>.json,
// schema 2, its parts, its id, the roster's and template's ids and the
// roster's commit beside the effective config, named by the 16-hex id. A
// file named otherwise, or of another schema, is refused.
package configrecord

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"

	fwrite "github.com/birdtable/go-files/write"
)

// Unread is a roster commit that could not be read (R5).
const Unread = "unread"

// Uncommitted is a roster commit that does not name what the start read:
// one of the roster's files was changed, staged or new since it.
const Uncommitted = "uncommitted"

var commitOK = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)

// Schema2 is the stored configuration's schema: its parts and the three
// ids beside the effective config (11.3).
const Schema2 = 2

var idOK = regexp.MustCompile(`^[0-9a-f]{16}$`)

// A Part is one input of a configuration version, as the version package
// builds it and a config_parts row holds it. Fields a kind has no use for
// are "".
type Part struct {
	Kind        string `json:"part_kind"`
	Name        string `json:"name"`
	Digest      string `json:"digest"`
	Level       string `json:"level"`
	Mode        string `json:"mode"`
	ValueDigest string `json:"value_digest"`
}

// A Config is one stored configuration, config/<id>.json.
type Config struct {
	Schema int `json:"schema"`
	// ID is the config_version, 16 hex, which the file is named by.
	ID string `json:"id"`
	// RosterVersion and TemplateVersion are the roster's and the template's
	// ids when the start ran, 16 hex, "" where they were not read (R5).
	RosterVersion   string `json:"rosterVersion,omitempty"`
	TemplateVersion string `json:"templateVersion,omitempty"`
	// RosterCommit is the roster clone's last commit to the roster's files
	// when the start ran, its full object name: Uncommitted where one of
	// them differed from it on disk, Unread where it could not be read
	// (R5). Keep never writes ""; a file kept before versions named their
	// commit reads with "".
	RosterCommit string `json:"rosterCommit,omitempty"`
	// Parts are the version's parts, kept in their canonical order.
	Parts []Part `json:"parts,omitempty"`
	// Effective is the effective config as internal/config writes it.
	Effective json.RawMessage `json:"effective"`
}

// Keep writes c to dir as <id>.json, schema 2, its parts in their canonical
// order (the version package's: kind, name, level, digest, mode, value
// digest), so one version is one file, byte for byte, however its parts came.
func Keep(dir string, c Config) error {
	c.Schema = Schema2
	c.Parts = slices.Clone(c.Parts)
	slices.SortStableFunc(c.Parts, func(a, b Part) int {
		return cmp.Or(
			cmp.Compare(a.Kind, b.Kind),
			cmp.Compare(a.Name, b.Name),
			cmp.Compare(a.Level, b.Level),
			cmp.Compare(a.Digest, b.Digest),
			cmp.Compare(a.Mode, b.Mode),
			cmp.Compare(a.ValueDigest, b.ValueDigest),
		)
	})
	if c.RosterCommit == "" {
		return errors.New("a configuration version that does not say its roster's commit: unread is " + Unread + ", never empty")
	}
	if err := c.check2(); err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return fwrite.File(filepath.Join(dir, c.ID+".json"), append(b, '\n'), fwrite.Mode(0o600))
}

// Stored reads the configuration version kept in dir under id, 16 hex, a
// schema-2 file. Any other name is refused, a 12-hex config hash among them.
func Stored(dir, id string) (Config, error) {
	if !idOK.MatchString(id) {
		return Config{}, fmt.Errorf("%q is not a config version", id)
	}
	b, err := os.ReadFile(filepath.Join(dir, id+".json")) //nolint:gosec // skein's own state folder
	if err != nil {
		return Config{}, err
	}
	var head struct {
		Schema int `json:"schema"`
	}
	if err := json.Unmarshal(b, &head); err != nil {
		return Config{}, fmt.Errorf("config %s: %w", id, err)
	}
	switch {
	case head.Schema == Schema2:
		var c Config
		if err := json.Unmarshal(b, &c); err != nil {
			return Config{}, fmt.Errorf("config %s: %w", id, err)
		}
		if c.ID != id {
			return Config{}, fmt.Errorf("config %s holds version %q", id, c.ID)
		}
		if err := c.check2(); err != nil {
			return Config{}, fmt.Errorf("config %s: %w", id, err)
		}
		return c, nil
	default:
		return Config{}, fmt.Errorf("config %s is schema %d, and this build reads %d", id, head.Schema, Schema2)
	}
}

// check2 holds a schema-2 config to its shape.
func (c Config) check2() error {
	if !idOK.MatchString(c.ID) {
		return fmt.Errorf("%q is not a config version", c.ID)
	}
	for name, v := range map[string]string{"roster": c.RosterVersion, "template": c.TemplateVersion} {
		if v != "" && !idOK.MatchString(v) {
			return fmt.Errorf("%q is not a %s version", v, name)
		}
	}
	switch rc := c.RosterCommit; {
	case rc == "", rc == Unread, rc == Uncommitted, commitOK.MatchString(rc):
	default:
		return fmt.Errorf("%q is not a roster commit", rc)
	}
	if len(c.Parts) == 0 {
		return errors.New("a configuration version without its parts")
	}
	if !json.Valid(c.Effective) || !bytes.HasPrefix(bytes.TrimSpace(c.Effective), []byte("{")) {
		return errors.New("a configuration version without its effective config")
	}
	return nil
}
