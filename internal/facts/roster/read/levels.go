package read

// A level of autonomy is [levels.<name>] in skein.toml: who may
// approve, what proofs a change needs, what may land
// unreviewed, whether a party other than the builder checks it, how long a
// review may take, how many clean outcomes earn it, which events drop it,
// and whether approvals are on for the agents it governs. It is read at
// project level only, each key with its line; a key outside the eight is a
// finding, never dropped quietly.

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/nearest"
)

// The eight keys of a level, in the order the roster documents them.
const (
	KeyApprove          = "approve"
	KeyProve            = "prove"
	KeyCommit           = "commit"
	KeyIndependentCheck = "independent_check"
	KeyReviewBudget     = "review_budget"
	KeyEarnedAfter      = "earned_after"
	KeyDropOn           = "drop_on"
	KeyApprovals        = "approvals"
)

// wantBool is what a key holding a bool wants.
const wantBool = "true or false"

// LevelKeys are the keys a level may hold; any other is a finding.
func LevelKeys() []string {
	return []string{KeyApprove, KeyProve, KeyCommit, KeyIndependentCheck, KeyReviewBudget, KeyEarnedAfter, KeyDropOn, KeyApprovals}
}

// Project is the config level levels are read at: skein.toml's.
const Project = "project"

// A Source is where a value was written: the config level, the file as the
// person knows it and the line, 0 when the file holds no line for it.
type Source struct {
	Level, File string
	Line        int
}

// A Level is one [levels.<name>] table. Sources holds a key's source for
// each key the table sets; a key it leaves out has none and its zero value.
type Level struct {
	Name string
	// At is the table's own header.
	At Source
	// Approve are who may approve, Prove the proofs a change needs, Commit
	// the paths that may land unreviewed and DropOn the events that drop the
	// level.
	Approve, Prove, Commit, DropOn []string
	// IndependentCheck is whether a party other than the builder checks.
	IndependentCheck bool
	// ReviewBudget is how long a review may take.
	ReviewBudget time.Duration
	// EarnedAfter is the count of clean outcomes that earns the level.
	EarnedAfter int
	// Approvals is whether approvals are on for the agents the level
	// governs: false where the table leaves it out (ruling 56).
	Approvals bool
	Sources   map[string]Source
}

// A Finding is a key the reader could not take, with its source.
type Finding struct {
	At         Source
	Level, Key string
	Text       string
}

func (f Finding) String() string { return fmt.Sprintf("%s:%d: %s", f.At.File, f.At.Line, f.Text) }

// Levels reads every [levels.<name>] of src, the roster shown as show, in
// the order the file writes them. A file TOML cannot parse is an error
// naming its line; a key that is not one of the seven, or a value of the
// wrong shape, is a finding and the level is read without it.
func Levels(show string, src []byte) ([]Level, []Finding, error) {
	m, err := Tree(show, src)
	if err != nil {
		return nil, nil, err
	}
	lines := keyLines(src)
	at := func(path string) Source { return Source{Level: Project, File: show, Line: lineOf(lines, path)} }
	raw, ok := m["levels"]
	if !ok {
		return nil, nil, nil
	}
	tables, ok := raw.(map[string]any)
	if !ok {
		return nil, []Finding{{At: at("levels"), Key: "levels", Text: "levels is a table of [levels.<name>], one per level"}}, nil
	}
	var out []Level
	var finds []Finding
	for name, v := range tables {
		path := "levels." + name
		t, ok := v.(map[string]any)
		if !ok {
			finds = append(finds, Finding{At: at(path), Level: name, Key: name, Text: fmt.Sprintf("levels.%s is a table: [levels.%s]", name, name)})
			continue
		}
		l := Level{Name: name, At: at(path), Sources: map[string]Source{}}
		for k, val := range t {
			src := at(path + "." + k)
			if why := l.set(k, val); why != "" {
				finds = append(finds, Finding{At: src, Level: name, Key: k, Text: fmt.Sprintf("levels.%s.%s: %s", name, k, why)})
				continue
			}
			l.Sources[k] = src
		}
		out = append(out, l)
	}
	slices.SortFunc(out, func(a, b Level) int { return a.At.Line - b.At.Line })
	slices.SortFunc(finds, func(a, b Finding) int { return a.At.Line - b.At.Line })
	return out, finds, nil
}

// set takes v as the level's key k, and says why when it can't.
func (l *Level) set(k string, v any) string {
	switch k {
	case KeyApprove:
		return strs(v, &l.Approve, "the agents and kinds who may approve")
	case KeyProve:
		return strs(v, &l.Prove, "the proofs a change needs")
	case KeyCommit:
		return strs(v, &l.Commit, "the paths that may land unreviewed")
	case KeyDropOn:
		return strs(v, &l.DropOn, "the events that drop the level")
	case KeyIndependentCheck:
		b, ok := v.(bool)
		if !ok {
			return wantBool
		}
		l.IndependentCheck = b
	case KeyApprovals:
		b, ok := v.(bool)
		if !ok {
			return wantBool
		}
		l.Approvals = b
	case KeyReviewBudget:
		s, ok := v.(string)
		if !ok {
			return `a duration in quotes, such as "30m" or "2h"`
		}
		d, err := time.ParseDuration(s)
		if err != nil || d <= 0 {
			return fmt.Sprintf(`%q is no duration: write one such as "30m" or "2h"`, s)
		}
		l.ReviewBudget = d
	case KeyEarnedAfter:
		n, ok := v.(int64)
		if !ok || n < 0 {
			return "a count of clean outcomes, 0 or more"
		}
		l.EarnedAfter = int(n)
	default:
		why := fmt.Sprintf("a level holds no key %s; its keys are %s", k, strings.Join(LevelKeys(), ", "))
		if near := nearest.Name(k, LevelKeys()); near != "" {
			why += fmt.Sprintf(". Did you mean %s?", near)
		}
		return why
	}
	return ""
}

// strs takes v as a list of strings into dst; what says what the list holds.
func strs(v any, dst *[]string, what string) string {
	vs, ok := v.([]any)
	if !ok {
		return "a list of " + what
	}
	out := make([]string, 0, len(vs))
	for _, e := range vs {
		s, ok := e.(string)
		if !ok {
			return "a list of " + what + ", each in quotes"
		}
		out = append(out, s)
	}
	*dst = out
	return ""
}

// cut is a header line without its trailing comment.
func cut(t string) string {
	if i := strings.Index(t, "#"); i >= 0 {
		return strings.TrimSpace(t[:i])
	}
	return t
}

// equals is the index of the = that ends a key, outside quotes, -1 for none.
func equals(t string) int {
	var q byte
	for i := 0; i < len(t); i++ {
		switch c := t[i]; {
		case q != 0 && c == q:
			q = 0
		case q != 0:
		case c == '"' || c == '\'':
			q = c
		case c == '=':
			return i
		}
	}
	return -1
}

// splitKey is a dotted key's parts, with quotes taken off.
func splitKey(k string) []string {
	var parts []string
	var b strings.Builder
	var q byte
	for i := 0; i < len(k); i++ {
		switch c := k[i]; {
		case q != 0 && c == q:
			q = 0
		case q != 0:
			b.WriteByte(c)
		case c == '"' || c == '\'':
			q = c
		case c == '.':
			parts = append(parts, strings.TrimSpace(b.String()))
			b.Reset()
		default:
			b.WriteByte(c)
		}
	}
	return append(parts, strings.TrimSpace(b.String()))
}

// scan follows a value across lines: brackets and braces outside strings,
// and multi-line strings, so a key inside one is not read as a key.
type scan struct {
	depth int
	multi string // `"""` or `'''` while inside one
}

func (s *scan) open() bool { return s.depth > 0 || s.multi != "" }

func (s *scan) feed(v string) {
	for i := 0; i < len(v); i++ {
		if s.multi != "" {
			if strings.HasPrefix(v[i:], s.multi) {
				i += 2
				s.multi = ""
			}
			continue
		}
		switch c := v[i]; {
		case strings.HasPrefix(v[i:], `"""`) || strings.HasPrefix(v[i:], `'''`):
			s.multi = v[i : i+3]
			i += 2
		case c == '"' || c == '\'':
			if i = closing(v, i); i < 0 {
				return
			}
		case c == '#':
			return
		case c == '[' || c == '{':
			s.depth++
		case (c == ']' || c == '}') && s.depth > 0:
			s.depth--
		}
	}
}

// closing is the index of the quote that closes the string opening at i,
// -1 when the line ends first.
func closing(v string, i int) int {
	q := v[i]
	for j := i + 1; j < len(v); j++ {
		switch {
		case q == '"' && v[j] == '\\':
			j++
		case v[j] == q:
			return j
		}
	}
	return -1
}
