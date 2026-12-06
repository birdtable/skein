package roster

// Which configured incident types skein can raise. The
// types and their severities are the roster's; the detectors are skein's.
// A type the roster counts that no detector raises is a check warning,
// never a silent no-op: the roster believes it is watched for and it is not.
// The types come in as values, read by facts/roster/read.

import (
	"fmt"
	"slices"
	"strings"
)

// Detected are the incident types skein ships a detector for.
var Detected = []string{"guard_gap", "repeated_denial", "secret_leak"}

// awaiting is whether name is one of the types no detector raises.
func awaiting(name string) bool { return name == "cost_runaway" || name == "broken_main" }

// An IncidentType is one configured type and where it was written.
type IncidentType struct {
	Name, File string
	Line       int
}

// An IncidentWarning is a configured type no detector raises, at its line.
type IncidentWarning struct {
	Type, File string
	Line       int
	Text       string
}

func (w IncidentWarning) String() string { return fmt.Sprintf("%s:%d: %s", w.File, w.Line, w.Text) }

// IncidentFindings are the warnings for types, in their order: one for
// each that no detector raises.
func IncidentFindings(types []IncidentType) []IncidentWarning {
	var out []IncidentWarning
	for _, t := range types {
		if slices.Contains(Detected, t.Name) {
			continue
		}
		text := fmt.Sprintf("incidents.types.%s: no detector raises %s; it is configured and nothing will raise it", t.Name, t.Name)
		if !awaiting(t.Name) {
			text = fmt.Sprintf("incidents.types.%s: skein has no detector for %s; it detects %s, so nothing will raise it", t.Name, t.Name, strings.Join(Detected, ", "))
		}
		out = append(out, IncidentWarning{Type: t.Name, File: t.File, Line: t.Line, Text: text})
	}
	return out
}
