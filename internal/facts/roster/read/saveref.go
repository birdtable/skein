package read

// save_ref names the ref a stand-down saves an agent's work to (#1912,
// G-520): a ref the repo's pre-push gate does not guard, such as
// refs/skein/save/{agent}, where {agent} is the agent's name. It is a
// project key in skein.toml. Unset, nothing is saved to a ref, which is
// today's stand-down.

import (
	"fmt"
	"strings"
)

// KeySaveRef is the key that names the save ref.
const KeySaveRef = "save_ref"

// AgentPlaceholder is the part of a save ref the agent's name takes.
const AgentPlaceholder = "{agent}"

// A SaveRef is the ref skein.toml names for a stand-down's save. Set is
// false when the roster does not name one; At is then the zero Source.
type SaveRef struct {
	Ref string
	Set bool
	At  Source
}

// For is the ref the save of agent goes to: Ref with {agent} replaced by
// the agent's name, "" when no ref is set.
func (s SaveRef) For(agent string) string {
	if !s.Set {
		return ""
	}
	return strings.ReplaceAll(s.Ref, AgentPlaceholder, agent)
}

// SaveRefOf reads the top-level save_ref of skein.toml, shown as show. A
// roster without it is not set. A value that is not a quoted string, or
// not a ref name git takes, is a finding at its line saying why, and the
// roster reads as not set, so a stand-down never pushes to a ref git
// refuses.
func SaveRefOf(show string, src []byte) (SaveRef, []Finding, error) {
	m, err := Tree(show, src)
	if err != nil {
		return SaveRef{}, nil, err
	}
	v, ok := m[KeySaveRef]
	if !ok {
		return SaveRef{}, nil, nil
	}
	at := Source{Level: Project, File: show, Line: lineOf(keyLines(src), KeySaveRef)}
	ref, ok := v.(string)
	if !ok {
		return SaveRef{}, []Finding{{At: at, Key: KeySaveRef, Text: `save_ref: a ref name in quotes, such as "refs/skein/save/{agent}"`}}, nil
	}
	if why := badRef(ref); why != "" {
		return SaveRef{}, []Finding{{At: at, Key: KeySaveRef, Text: fmt.Sprintf("save_ref: %q is not a ref git takes: %s", ref, why)}}, nil
	}
	return SaveRef{Ref: ref, Set: true, At: at}, nil, nil
}

// badRef is why ref is not a full ref name git would take, as
// git check-ref-format reads one, with {agent} standing for a name: ""
// when it is one. It runs no git.
func badRef(ref string) string {
	if !strings.HasPrefix(ref, "refs/") {
		return "it starts with refs/, such as refs/skein/save/{agent}"
	}
	name := strings.ReplaceAll(ref, AgentPlaceholder, "agent")
	if strings.ContainsAny(name, "{}") {
		return "the only {…} it takes is {agent}" // so no @{ is left either
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f || strings.ContainsRune(" ~^:?*[\\", r) {
			return fmt.Sprintf("it holds %q, which a ref name cannot", r)
		}
	}
	switch {
	case strings.Contains(name, ".."):
		return "it holds .., which a ref name cannot"
	case strings.HasSuffix(name, "/") || strings.Contains(name, "//"):
		return "a part of it is empty"
	case strings.HasSuffix(name, "."):
		return "it ends with a dot"
	}
	for part := range strings.SplitSeq(name, "/") {
		if strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".lock") {
			return fmt.Sprintf("its part %q starts with a dot or ends with .lock", part)
		}
	}
	return ""
}
