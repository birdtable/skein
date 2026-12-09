package read

// [states.<name>] in skein.toml: what each state of the project allows. A
// state is what [phases.<name>] holds today, under the name the roster is
// moving to: the roles that may start, the repos a push may reach, whether
// the state runs unattended and who may ask a person while it does. The
// [phase] file locator keeps its name, and rollout stays in [phases].

import (
	"fmt"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/kernel/nearest"
)

// The keys of a [states.<name>] table.
const (
	KeyRoles      = "roles"
	KeyRepos      = "repos"
	KeyUnattended = "unattended"
	KeyAsk        = "ask"
	KeyTell       = "tell"
	KeyAskMode    = "ask_mode"
)

// AskModes are the values ask_mode takes, formation's AskModes word for
// word (a test holds the two equal).
func AskModes() []string { return []string{"record", "block"} }

// wantBool is what a key holding a bool wants.
const wantBool = "true or false"

// StateKeys are the keys a state may hold; any other is a finding.
func StateKeys() []string {
	return []string{KeyRoles, KeyRepos, KeyUnattended, KeyAsk, KeyTell, KeyAskMode}
}

// A State is one [states.<name>] table. Sources holds a key's source for
// each key the table sets; a key it leaves out has none and its zero value.
type State struct {
	Name string
	// At is the table's own header.
	At Source
	// Roles are the roles and kinds that may start in the state, "*" for
	// any; Repos the repos, owner/name or "*", a push may reach.
	Roles, Repos []string
	// Unattended is whether the state runs with no person at hand.
	Unattended bool
	// Ask are the agents, kinds or roles that may still ask a person while
	// the state is unattended.
	Ask []string
	// Tell are the notice kinds a person is still sent while it is
	// unattended, and AskMode what a question to a person does then:
	// record or block.
	Tell    []string
	AskMode string
	Sources map[string]Source
}

// States reads every [states.<name>] of src, the roster shown as show, in
// the order the file writes them. A file TOML cannot parse is an error
// naming its line; a key that is not one of StateKeys, or a value of the
// wrong shape, is a finding and the state is read without it. An ask in a
// state that is not unattended is a finding too: nobody is away to be asked
// for, and the list would be read as a rule that holds nothing.
func States(show string, src []byte) ([]State, []Finding, error) {
	m, err := Tree(show, src)
	if err != nil {
		return nil, nil, err
	}
	lines := keyLines(src)
	at := func(path string) Source { return Source{Level: Project, File: show, Line: lineOf(lines, path)} }
	raw, ok := m["states"]
	if !ok {
		return nil, nil, nil
	}
	tables, ok := raw.(map[string]any)
	if !ok {
		return nil, []Finding{{At: at("states"), Key: "states", Text: "states is a table of [states.<name>], one per state"}}, nil
	}
	var out []State
	var finds []Finding
	for name, v := range tables {
		s, f, ok := stateOf(name, v, at)
		finds = append(finds, f...)
		if ok {
			out = append(out, s)
		}
	}
	slices.SortFunc(out, func(a, b State) int { return a.At.Line - b.At.Line })
	slices.SortFunc(finds, func(a, b Finding) int { return a.At.Line - b.At.Line })
	return out, finds, nil
}

// stateOf reads the table v as the state name, with a finding for each key it
// could not take; ok is false when v is no table at all.
func stateOf(name string, v any, at func(string) Source) (s State, finds []Finding, ok bool) {
	path := "states." + name
	find := func(src Source, key, why string) {
		finds = append(finds, Finding{At: src, Level: name, Key: key, Text: path + why})
	}
	t, isTable := v.(map[string]any)
	if !isTable {
		find(at(path), name, fmt.Sprintf(" is a table: [%s]", path))
		return State{}, finds, false
	}
	s = State{Name: name, At: at(path), Sources: map[string]Source{}}
	for k, val := range t {
		if why := s.set(k, val); why != "" {
			find(at(path+"."+k), k, "."+k+": "+why)
		} else {
			s.Sources[k] = at(path + "." + k)
		}
	}
	if len(s.Ask) > 0 && !s.Unattended {
		find(s.Sources[KeyAsk], KeyAsk, ".ask: lists who may ask a person in an unattended state, and the state is not unattended")
	}
	return s, finds, true
}

// set takes v as the state's key k, and says why when it can't.
func (s *State) set(k string, v any) string {
	switch k {
	case KeyRoles:
		return strs(v, &s.Roles, `the roles and kinds that may start, or "*"`)
	case KeyRepos:
		if why := strs(v, &s.Repos, `the repos a push may reach, owner/name or "*"`); why != "" {
			return why
		}
		for _, r := range s.Repos {
			if r != "*" && strings.Count(r, "/") != 1 {
				s.Repos = nil
				return fmt.Sprintf(`%q is not owner/name or "*"`, r)
			}
		}
	case KeyUnattended:
		b, ok := v.(bool)
		if !ok {
			return wantBool
		}
		s.Unattended = b
	case KeyAsk:
		return strs(v, &s.Ask, "the agents, kinds or roles that may ask a person")
	case KeyTell:
		return strs(v, &s.Tell, "the notice kinds a person is still sent")
	case KeyAskMode:
		m, ok := v.(string)
		if !ok || !slices.Contains(AskModes(), m) {
			return `"record" or "block"`
		}
		s.AskMode = m
	default:
		why := fmt.Sprintf("a state holds no key %s; its keys are %s", k, strings.Join(StateKeys(), ", "))
		if near := nearest.Name(k, StateKeys()); near != "" {
			why += fmt.Sprintf(". Did you mean %s?", near)
		}
		return why
	}
	return ""
}
