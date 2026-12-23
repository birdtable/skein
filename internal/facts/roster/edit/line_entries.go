package edit

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	tomledit "github.com/npikall/toml-edit"
)

// entryKeys are the keys an edit may set on an [agents] line, in the order
// it adds them: a new key goes at the end of the line's braces.
func entryKeys() []string {
	return []string{"kind", "team", "reports_to", "repo", "worktree", "dir", "start", "summary"}
}

// SetEntry is src with name's [agents] line given set's keys, each added or
// replaced, and unset's taken out. The line must be the one-line form,
// `name = { ... }`; a [agents.<name>] table is an error, as is a name with
// no line.
func SetEntry(src []byte, name string, set map[string]string, unset ...string) ([]byte, error) {
	for k := range set {
		if !slices.Contains(entryKeys(), k) {
			return nil, fmt.Errorf("%s is not a key of an [agents] line", k)
		}
	}
	if _, err := entryAt(src, name); err != nil {
		return nil, err
	}
	d, err := tomledit.Parse(string(src))
	if err != nil {
		return nil, err
	}
	for _, k := range unset {
		if err := d.Delete(agentsTable, name, k); err != nil && !errors.Is(err, tomledit.ErrNotFound) {
			return nil, err
		}
	}
	for _, k := range entryKeys() {
		v, ok := set[k]
		if !ok {
			continue
		}
		if err := put(d, []string{agentsTable, name, k}, v); err != nil {
			return nil, err
		}
	}
	return []byte(d.String()), nil
}

// RemoveEntry is src without name's [agents] line and the comment that touches
// it from above, which is the line's own.
func RemoveEntry(src []byte, name string) ([]byte, error) {
	e, err := entryAt(src, name)
	if err != nil {
		return nil, err
	}
	d, err := tomledit.Parse(string(src))
	if err != nil {
		return nil, err
	}
	if err := d.Delete(agentsTable, name); err != nil {
		return nil, err
	}
	return keepAbove(src, []byte(d.String()), e.line), nil
}

// EntryText is name's one line under [agents], trimmed, "" when it has none.
func EntryText(src []byte, name string) string {
	e, err := entryAt(src, name)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(strings.Split(string(src), "\n")[e.line-1])
}
