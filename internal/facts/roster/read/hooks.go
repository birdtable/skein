package read

// A team hook is a [[hook]] block: a program the team names, run on an
// event, that allows, denies or records (11.1, G-070). It has eight keys:
//
//   - name, its name in refusals and costs;
//   - on, the event it runs on, such as tool.before;
//   - run, the program and its arguments, one word each, read by no shell;
//   - mode, closed or open;
//   - timeout, how long it may run;
//   - budget, its share as { tokens, ms };
//   - records, the custom event kinds it may write;
//   - scope, the agents and kinds it runs for.
//
// It is read at project, kind and agent level, each file on its own, every
// key with its line. How the levels add up is the merge's, not this reader's,
// and running a hook is the adapter's (internal/adapters/hookrun).

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/nearest"
)

// The keys of a hook, in order; KeyMode is a rule's too and KeyBudget a kind file's.
const (
	KeyName    = "name"
	KeyOn      = "on"
	KeyRun     = "run"
	KeyTimeout = "timeout"
	KeyRecords = "records"
	KeyScope   = "scope"
)

// HookKeys are the keys a hook may hold; any other is a finding.
func HookKeys() []string {
	return []string{KeyName, KeyOn, KeyRun, KeyMode, KeyTimeout, KeyBudget, KeyRecords, KeyScope}
}

// The keys of a hook's budget.
const (
	KeyBudgetTokens = "tokens"
	KeyBudgetMs     = "ms"
)

// HookBudgetKeys are the keys a hook's budget may hold.
func HookBudgetKeys() []string { return []string{KeyBudgetTokens, KeyBudgetMs} }

// A HookBudget is a hook's share: the tokens its output may count and the
// milliseconds it may take. 0 is a limit the budget does not set.
type HookBudget struct {
	Tokens int64
	Ms     int64
}

// A Hook is one [[hook]] block. Mode is ModeClosed unless the block says
// open; a key the block leaves out has its zero value and no Source.
type Hook struct {
	Name string
	// At is the block's own [[hook]] header.
	At Source
	// On is the event word the hook runs on.
	On string
	// Run is the program and its arguments, one word each.
	Run  []string
	Mode string
	// Timeout is how long the hook may run, 0 when unset.
	Timeout time.Duration
	Budget  HookBudget
	// Records are the custom event kinds the hook may write.
	Records []string
	// Scope are the agents and kinds the hook runs for; none is every one.
	Scope   []string
	Sources map[string]Source
}

// eventWord is an event's word: lower-case words joined by dots, at least
// two, such as tool.before or acme.reconciled.
var eventWord = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)+$`)

// hookName is a hook's name: a lower-case word, with digits, - and _.
var hookName = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)

// Hooks reads every [[hook]] of src, a file at level shown as show, in the
// order the file writes them. A level hooks are not read at, and a file TOML
// cannot parse, are errors. A key that is not a hook's and a value of the
// wrong shape are findings at their lines, and the hook is read without that
// key. A hook with no name, on or run, or with a name an earlier hook of the
// file took, is a finding and is left out: it is never read as a hook that
// runs nothing.
func Hooks(level, show string, src []byte) ([]Hook, []Finding, error) {
	if !slices.Contains(RuleLevels, level) {
		return nil, nil, fmt.Errorf("%s: hooks are read at %s level, not %q", show, strings.Join(RuleLevels, ", "), level)
	}
	m, err := Tree(show, src)
	if err != nil {
		return nil, nil, err
	}
	lines := keyLines(src)
	at := func(path string) Source { return Source{Level: level, File: show, Line: lineOf(lines, path)} }
	raw, ok := m["hook"]
	if !ok {
		return nil, nil, nil
	}
	blocks, ok := raw.([]any)
	if !ok {
		return nil, []Finding{{At: at("hook"), Key: "hook", Text: "hook is a list of [[hook]] blocks, one per hook"}}, nil
	}
	var out []Hook
	var finds []Finding
	named := map[string]bool{}
	for i, v := range blocks {
		path := fmt.Sprintf("hook[%d]", i)
		t, ok := v.(map[string]any)
		if !ok {
			finds = append(finds, Finding{At: at(path), Key: "hook", Text: "a hook is a [[hook]] block"})
			continue
		}
		h := Hook{At: at(path), Mode: ModeClosed, Sources: map[string]Source{}}
		type bad struct{ k, why string }
		var bads []bad
		for _, k := range sortedKeys(t) {
			if why := h.set(k, t[k]); why != "" {
				bads = append(bads, bad{k, why})
				continue
			}
			h.Sources[k] = at(path + "." + k)
		}
		// Named only now, so a key that sorts before name still names the hook.
		for _, b := range bads {
			finds = append(finds, Finding{At: at(path + "." + b.k), Key: h.key(i) + "." + b.k, Text: fmt.Sprintf("%s.%s: %s", h.show(i), b.k, b.why)})
		}
		if f, ok := h.whole(i, named); !ok {
			finds = append(finds, f)
			continue
		}
		named[h.Name] = true
		out = append(out, h)
	}
	slices.SortStableFunc(finds, func(a, b Finding) int { return a.At.Line - b.At.Line })
	return out, finds, nil
}

// whole is whether h can run: a name no earlier hook took, an event and a
// program. When it can't, the finding says what it lacks.
func (h Hook) whole(i int, named map[string]bool) (Finding, bool) {
	var lacks []string
	for _, k := range []string{KeyName, KeyOn, KeyRun} {
		if _, ok := h.Sources[k]; !ok {
			lacks = append(lacks, k)
		}
	}
	switch {
	case len(lacks) > 0:
		return Finding{At: h.At, Key: h.key(i), Text: fmt.Sprintf("%s is not read: it has no %s, which every hook gives", h.show(i), strings.Join(lacks, ", "))}, false
	case named[h.Name]:
		return Finding{At: h.Sources[KeyName], Key: h.key(i) + "." + KeyName, Text: fmt.Sprintf("%s is not read: an earlier hook of this file has its name; give each hook a name of its own", h.show(i))}, false
	}
	return Finding{}, true
}

// key is the hook's key in a finding: its name, or hook[i] before it has one.
func (h Hook) key(i int) string {
	if h.Name != "" {
		return h.Name
	}
	return fmt.Sprintf("hook[%d]", i)
}

// show is the hook as a finding names it.
func (h Hook) show(i int) string {
	if h.Name != "" {
		return fmt.Sprintf("hook %s", h.Name)
	}
	return fmt.Sprintf("hook %d", i+1)
}

// set takes v as the hook's key k, and says why when it can't.
func (h *Hook) set(k string, v any) string {
	switch k {
	case KeyName:
		s, ok := v.(string)
		if !ok || !hookName.MatchString(s) {
			return "a word in quotes, lower-case, such as \"ticket-scope\""
		}
		h.Name = s
	case KeyOn:
		s, ok := v.(string)
		if !ok || !eventWord.MatchString(s) {
			return "an event word in quotes, such as \"tool.before\""
		}
		h.On = s
	case KeyRun:
		return h.setRun(v)
	case KeyMode:
		s, ok := v.(string)
		if !ok || (s != ModeClosed && s != ModeOpen) {
			return fmt.Sprintf("%q or %q", ModeClosed, ModeOpen)
		}
		h.Mode = s
	case KeyTimeout:
		s, ok := v.(string)
		d, err := time.ParseDuration(s)
		if !ok || err != nil || d <= 0 {
			return `a duration in quotes, such as "5s"`
		}
		h.Timeout = d
	case KeyBudget:
		return h.setBudget(v)
	case KeyRecords:
		return h.setRecords(v)
	case KeyScope:
		return strs(v, &h.Scope, "the agents and kinds it runs for")
	default:
		why := fmt.Sprintf("a hook holds no key %s; its keys are %s", k, strings.Join(HookKeys(), ", "))
		if near := nearest.Name(k, HookKeys()); near != "" {
			why += fmt.Sprintf(". Did you mean %s?", near)
		}
		return why
	}
	return ""
}

// setRun takes v as the program and its arguments.
func (h *Hook) setRun(v any) string {
	const what = "the program and each argument, such as [\"scripts/scope-check\", \"--ticket\"]"
	if _, ok := v.(string); ok {
		return "a list, not one string: no shell reads it, so give " + what
	}
	var run []string
	if why := strs(v, &run, what); why != "" {
		return why
	}
	if len(run) == 0 || strings.TrimSpace(run[0]) == "" {
		return "a list that starts with the program: " + what
	}
	h.Run = run
	return ""
}

// setBudget takes v as the hook's { tokens, ms }.
func (h *Hook) setBudget(v any) string {
	t, ok := v.(map[string]any)
	if !ok {
		return "a table, such as { tokens = 2000, ms = 500 }"
	}
	var b HookBudget
	for _, k := range sortedKeys(t) {
		n, ok := t[k].(int64)
		switch {
		case k != KeyBudgetTokens && k != KeyBudgetMs:
			return fmt.Sprintf("a budget holds no key %s; its keys are %s", k, strings.Join(HookBudgetKeys(), ", "))
		case !ok || n <= 0:
			return fmt.Sprintf("%s is a whole number above 0", k)
		case k == KeyBudgetTokens:
			b.Tokens = n
		default:
			b.Ms = n
		}
	}
	h.Budget = b
	return ""
}

// setRecords takes v as the event kinds the hook may write.
func (h *Hook) setRecords(v any) string {
	const what = "event kinds, such as \"acme.reconciled\""
	var rec []string
	if why := strs(v, &rec, what); why != "" {
		return why
	}
	for _, r := range rec {
		if !eventWord.MatchString(r) {
			return fmt.Sprintf("%q is no event kind: a list of %s", r, what)
		}
	}
	h.Records = rec
	return ""
}

// sortedKeys are m's keys in order, so findings come out the same each run.
func sortedKeys(m map[string]any) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	slices.Sort(ks)
	return ks
}
