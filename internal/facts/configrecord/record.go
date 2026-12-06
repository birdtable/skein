// Package configrecord is what a start keeps in an agent's config folder.
//
// The start record (9.1, 12.2 runs): one line per start in the config/started
// file, saying the configuration version it started with, whether it was a
// fresh start or a resume, the rule's reason, the context it carried and its
// run. An older file held the hash alone, and such a line still reads,
// its source unread (R5).
//
// The stored configuration (11.3, 12.2 config_versions): config/<id>.json, the
// version a start ran under. Schema 2 holds its parts, its id, the roster's
// and template's ids and the roster's commit beside the effective config,
// and is named by the 16-hex id; a schema-1 file, the effective config
// alone, is named by its 12-hex hash and still reads.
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
	"strings"

	fwrite "github.com/birdtable/go-files/write"
)

// A start's source: the rule's word (internal/plan's how), or unread for a
// line written before the record said it.
const (
	Fresh  = "fresh"
	Resume = "resume"
	Unread = "unread"
)

// A Record is one start.
type Record struct {
	// Hash is the configuration version the start ran under (D29).
	Hash string `json:"hash"`
	// Source is Fresh, Resume or Unread.
	Source string `json:"source"`
	// Reason is the rule's reason, as the plan says it: "resume: ..." or
	// "fresh: ...". "" where the line is unread.
	Reason string `json:"reason,omitempty"`
	// Context is the tokens the start carried: 0 for a fresh start, the last
	// context for a resume, nil where it could not be read (R5: unread is
	// never 0).
	Context *int64 `json:"context,omitempty"`
	// Run is the run the start opened or went on with.
	Run string `json:"run,omitempty"`
}

var hashOK = regexp.MustCompile(`^[0-9a-f]{12}$`)

// ErrPastResumeMax is a resume that would carry more context than its
// resume_max: the rule starts it fresh, so the record never says resume.
var ErrPastResumeMax = errors.New("a resume past resume_max is a fresh start")

// Start is the record of a start of hash, its source and reason from the
// rule. A fresh start carries 0, whatever context came before it. A resume
// carries last, its session's last context (nil where it could not be read),
// and one past resumeMax (resume_max, in tokens) is refused.
func Start(hash, source, reason string, last *int64, resumeMax int64, run string) (Record, error) {
	r := Record{Hash: hash, Source: source, Reason: reason, Run: run}
	switch source {
	case Fresh:
		r.Context = new(int64)
	case Resume:
		if last != nil && *last > resumeMax {
			return Record{}, fmt.Errorf("%w: %d tokens, more than %d", ErrPastResumeMax, *last, resumeMax)
		}
		r.Context = last
	default:
		return Record{}, fmt.Errorf("a start's source is %s or %s, not %q", Fresh, Resume, source)
	}
	return r, r.check()
}

func (r Record) check() error {
	if !hashOK.MatchString(r.Hash) {
		return fmt.Errorf("%q is not a config hash", r.Hash)
	}
	if strings.ContainsAny(r.Reason, "\r\n") {
		return errors.New("a start's reason is one line")
	}
	return nil
}

// line is r as its one line of the file, without the newline.
func (r Record) line() ([]byte, error) {
	if err := r.check(); err != nil {
		return nil, err
	}
	return json.Marshal(r)
}

// parse reads one line: a record, or a bare hash an older skein wrote,
// which reads as a start whose source is unread.
func parse(s string) (Record, error) {
	if hashOK.MatchString(s) {
		return Record{Hash: s, Source: Unread}, nil
	}
	var r Record
	if err := json.Unmarshal([]byte(s), &r); err != nil {
		return Record{}, fmt.Errorf("neither a hash nor a record: %w", err)
	}
	switch r.Source {
	case Fresh, Resume:
	default:
		return Record{}, fmt.Errorf("source %q is neither %s nor %s", r.Source, Fresh, Resume)
	}
	if r.Source == Fresh && (r.Context == nil || *r.Context != 0) {
		return Record{}, errors.New("a fresh start that carried context")
	}
	return r, r.check()
}

// Uncommitted is a roster commit that does not name what the start read:
// one of the roster's files was changed, staged or new since it.
const Uncommitted = "uncommitted"

var commitOK = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)

// The stored configuration's schemas: 1 is the effective config alone, as
// an older skein wrote it; 2 adds its parts and the three ids (11.3).
const (
	Schema1 = 1
	Schema2 = 2
)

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
	// ID is the config_version, 16 hex, in schema 2; in schema 1 it is the
	// 12-hex hash the file is named by, which the file itself does not hold
	// apart from its effective config.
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
	// Parts are the version's parts, kept in their canonical order. A
	// schema-1 file has none.
	Parts []Part `json:"parts,omitempty"`
	// Effective is the effective config as internal/config writes it. A
	// schema-1 file is this and nothing else.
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

// Stored reads the configuration kept in dir under id, the value a session
// holds in SKEIN_CONFIG: a 16-hex id is a schema-2 file, a 12-hex hash a
// schema-1 one.
func Stored(dir, id string) (Config, error) {
	if !idOK.MatchString(id) && !hashOK.MatchString(id) {
		return Config{}, fmt.Errorf("%q is neither a config version nor a config hash", id)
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
	case head.Schema == Schema1 && hashOK.MatchString(id):
		return Config{Schema: Schema1, ID: id, Effective: json.RawMessage(bytes.TrimSpace(b))}, nil
	case head.Schema == Schema2 && idOK.MatchString(id):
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
	case head.Schema == Schema1 || head.Schema == Schema2:
		return Config{}, fmt.Errorf("config %s is schema %d, which is not named that way", id, head.Schema)
	default:
		return Config{}, fmt.Errorf("config %s is schema %d, and this build reads %d and %d", id, head.Schema, Schema1, Schema2)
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
