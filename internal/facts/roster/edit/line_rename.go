package edit

import (
	"fmt"
	"slices"

	tomledit "github.com/npikall/toml-edit"
)

// RenameAgent is src with the [agents] line old renamed to, and every
// reports_to under [agents] and every [teams.<team>] lead that named old
// naming to. The line must be the one-line form; a name already in use is
// an error. The key's own bytes are replaced where the parser found them,
// since toml-edit renames no key, and the values go through toml-edit.
func RenameAgent(src []byte, old, to string) ([]byte, error) {
	e, err := entryAt(src, old)
	if err != nil {
		return nil, err
	}
	d, err := tomledit.Parse(string(src))
	if err != nil {
		return nil, err
	}
	if _, ok := d.Get(agentsTable, to); ok {
		return nil, fmt.Errorf("%s already has a line under [agents]", to)
	}
	renamed := slices.Concat(src[:e.key.Offset], []byte(to), src[e.key.Offset+e.key.Length:])
	if d, err = tomledit.Parse(string(renamed)); err != nil {
		return nil, err
	}
	for _, under := range [][]string{{agentsTable}, {teamsTable}} {
		key := "reports_to"
		if under[0] == teamsTable {
			key = leadKey
		}
		for _, name := range children(renamed, under[0]) {
			path := []string{under[0], name, key}
			if v, err := d.GetString(path...); err == nil && v == old {
				if err := d.Set(path, to); err != nil {
					return nil, err
				}
			}
		}
	}
	return []byte(d.String()), nil
}
