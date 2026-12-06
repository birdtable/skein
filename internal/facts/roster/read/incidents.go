package read

// [incidents] in skein.toml: which incident types the
// project counts and how severe each is, after how many denials a repeated
// denial is one, and the pager that is told. The types and their severities
// are configuration; which of them skein can detect is the domain's to say.
// It is read at project level only, each key with its line; a key outside
// the three, or a severity outside the set, is a finding, never dropped
// quietly.

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/kernel/nearest"
)

// The keys of [incidents].
const (
	KeyTypes               = "types"
	KeyRepeatedDenialAfter = "repeated_denial_after"
	KeyPager               = "pager"
)

// IncidentKeys are the keys [incidents] may hold; any other is a finding.
var IncidentKeys = []string{KeyTypes, KeyRepeatedDenialAfter, KeyPager}

// Severities are the severities an incident type may have, least first.
var Severities = []string{"low", "medium", "high", "critical"}

// PagerNone is the one pager there is: nobody is paged.
const PagerNone = "none"

// An IncidentType is one entry of types: its name, its severity and where
// it was written.
type IncidentType struct {
	Name, Severity string
	At             Source
}

// An IncidentsTable is [incidents] as read. Types are in name order;
// RepeatedDenialAfter is 0 and Pager "" where the table leaves them out,
// and Sources holds a source for each key it sets.
type IncidentsTable struct {
	At                  Source
	Types               []IncidentType
	RepeatedDenialAfter int
	Pager               string
	Sources             map[string]Source
}

// Incidents reads [incidents] from src, the roster shown as show; ok is
// false when the file has none. A file TOML cannot parse is an error naming
// its line; a key, a type's severity or a value of the wrong shape is a
// finding, and the table is read without it.
func Incidents(show string, src []byte) (IncidentsTable, bool, []Finding, error) {
	m, err := Tree(show, src)
	if err != nil {
		return IncidentsTable{}, false, nil, err
	}
	raw, ok := m["incidents"]
	if !ok {
		return IncidentsTable{}, false, nil, nil
	}
	lines := keyLines(src)
	at := func(path string) Source { return Source{Level: Project, File: show, Line: lineOf(lines, path)} }
	t, ok := raw.(map[string]any)
	if !ok {
		return IncidentsTable{}, false, []Finding{{At: at("incidents"), Key: "incidents", Text: "incidents is a table: [incidents]"}}, nil
	}
	in := IncidentsTable{At: at("incidents"), Sources: map[string]Source{}}
	var finds []Finding
	for _, k := range slices.Sorted(maps.Keys(t)) {
		src := at("incidents." + k)
		bad := func(why string) { finds = append(finds, Finding{At: src, Key: k, Text: "incidents." + k + ": " + why}) }
		switch k {
		case KeyTypes:
			types, ok := t[k].(map[string]any)
			if !ok {
				bad(`a table of types and their severities, such as { guard_gap = "high" }`)
				continue
			}
			var more []Finding
			in.Types, more = incidentTypes(types, at)
			finds = append(finds, more...)
		case KeyRepeatedDenialAfter:
			n, ok := t[k].(int64)
			if !ok || n < 1 {
				bad("a count of denials, 1 or more")
				continue
			}
			in.RepeatedDenialAfter = int(n)
		case KeyPager:
			p, ok := t[k].(string)
			if !ok {
				bad(`a pager in quotes: "none"`)
				continue
			}
			if p != PagerNone {
				bad(fmt.Sprintf(`%q is not a pager skein has: it is "none", and nobody is paged`, p))
				continue
			}
			in.Pager = p
		default:
			why := fmt.Sprintf("[incidents] holds no key %s; its keys are %s", k, strings.Join(IncidentKeys, ", "))
			if near := nearest.Name(k, IncidentKeys); near != "" {
				why += fmt.Sprintf(". Did you mean %s?", near)
			}
			finds = append(finds, Finding{At: src, Key: k, Text: why})
			continue
		}
		in.Sources[k] = src
	}
	slices.SortStableFunc(finds, func(a, b Finding) int { return a.At.Line - b.At.Line })
	return in, true, finds, nil
}

// shown is a value as a finding quotes it.
func shown(v any) string {
	if s, ok := v.(string); ok {
		return fmt.Sprintf("%q", s)
	}
	return fmt.Sprintf("%v", v)
}

// incidentTypes are types' entries in name order, each with its severity;
// one whose severity is not in Severities is a finding instead.
func incidentTypes(types map[string]any, at func(string) Source) ([]IncidentType, []Finding) {
	var out []IncidentType
	var finds []Finding
	for _, name := range slices.Sorted(maps.Keys(types)) {
		src := at("incidents.types." + name)
		sev, ok := types[name].(string)
		if !ok || !slices.Contains(Severities, sev) {
			finds = append(finds, Finding{At: src, Key: name, Text: fmt.Sprintf("incidents.types.%s: %s is no severity: it is one of %s", name, shown(types[name]), strings.Join(Severities, ", "))})
			continue
		}
		out = append(out, IncidentType{Name: name, Severity: sev, At: src})
	}
	return out, finds
}
