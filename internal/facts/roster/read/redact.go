package read

// [rules.redact]: the tools whose output is cleared before the agent reads
// it, and the project's own patterns beside skein's, as written in one file:
//
//	[rules.redact]
//	tools = ["Bash", "Read"]
//	notify_lead = true
//	patterns = [{ name = "acme-token", expr = "acme_[0-9a-f]{32}" }]
//
// The reader gives each key as written and says which were set; the default
// is the roster package's (DefaultRedact), and what a pattern may be is
// CompileRedact's.

import (
	"fmt"
	"maps"
	"slices"
)

// KeyRedact is the [rules.<key>] that holds the clearing, which Rules does
// not read as a rule.
const KeyRedact = "redact"

// A RedactPattern is one of the project's patterns as written, and where.
type RedactPattern struct {
	Name, Expr string
	At         Source
}

// A RedactTable is [rules.redact] of one file. Set is whether the table is
// there at all; ToolsSet and NotifySet whether those keys are.
type RedactTable struct {
	Set, ToolsSet, NotifySet bool
	Tools                    []string
	Patterns                 []RedactPattern
	NotifyLead               bool
	At                       Source
}

// Redact reads [rules.redact] of src, the file shown as show at level. An
// absent table is the zero RedactTable. A file TOML cannot parse is an error
// naming its line; a key or an entry of the wrong shape is a finding and is
// left out.
func Redact(level, show string, src []byte) (RedactTable, []Finding, error) {
	m, err := Tree(show, src)
	if err != nil {
		return RedactTable{}, nil, err
	}
	rules, ok := m["rules"].(map[string]any)
	if !ok {
		return RedactTable{}, nil, nil
	}
	raw, ok := rules[KeyRedact]
	if !ok {
		return RedactTable{}, nil, nil
	}
	lines := keyLines(src)
	path := "rules." + KeyRedact
	at := func(p string) Source { return Source{Level: level, File: show, Line: lineOf(lines, p)} }
	t, ok := raw.(map[string]any)
	if !ok {
		return RedactTable{}, []Finding{{At: at(path), Level: level, Key: KeyRedact, Text: path + ` is a table: [rules.redact] with tools = ["Bash"]`}}, nil
	}
	r := redactReader{out: RedactTable{Set: true, At: at(path)}, path: path, level: level, at: at}
	for _, k := range slices.Sorted(maps.Keys(t)) {
		switch k {
		case "tools":
			r.tools(k, t[k])
		case "notify_lead":
			r.notify(k, t[k])
		case "patterns":
			r.patterns(k, t[k])
		default:
			r.bad(k, "holds tools, patterns and notify_lead, not "+k)
		}
	}
	return r.out, r.finds, nil
}

// redactReader holds what Redact has read of one table so far.
type redactReader struct {
	out         RedactTable
	finds       []Finding
	path, level string
	at          func(string) Source
}

func (r *redactReader) bad(k, text string) {
	r.finds = append(r.finds, Finding{At: r.at(r.path + "." + k), Level: r.level, Key: KeyRedact + "." + k, Text: r.path + "." + k + ": " + text})
}

func (r *redactReader) tools(k string, v any) {
	list, ok := v.([]any)
	if !ok {
		r.bad(k, `a list of tool names in quotes, such as ["Bash"]`)
		return
	}
	r.out.ToolsSet = true
	for _, e := range list {
		if s, ok := e.(string); ok && s != "" {
			r.out.Tools = append(r.out.Tools, s)
		} else {
			r.bad(k, fmt.Sprintf("%v is not a tool name in quotes", e))
		}
	}
}

func (r *redactReader) notify(k string, v any) {
	b, ok := v.(bool)
	if !ok {
		r.bad(k, "true or false")
		return
	}
	r.out.NotifySet, r.out.NotifyLead = true, b
}

func (r *redactReader) patterns(k string, v any) {
	list, ok := v.([]any)
	if !ok {
		r.bad(k, `a list of { name = "...", expr = "..." }`)
		return
	}
	for _, e := range list {
		p, ok := patternOf(e)
		if !ok {
			r.bad(k, fmt.Sprintf("%v is not { name = \"...\", expr = \"...\" }", e))
			continue
		}
		p.At = r.at(r.path + "." + k)
		r.out.Patterns = append(r.out.Patterns, p)
	}
}

// patternOf is an entry of patterns as written: a table with an expr, and a
// name that CompileRedact insists on later.
func patternOf(e any) (RedactPattern, bool) {
	t, ok := e.(map[string]any)
	if !ok {
		return RedactPattern{}, false
	}
	expr, ok := t["expr"].(string)
	if !ok || expr == "" {
		return RedactPattern{}, false
	}
	name, ok := t["name"].(string)
	if !ok {
		name = ""
	}
	return RedactPattern{Name: name, Expr: expr}, true
}
