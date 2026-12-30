package edit

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/birdtable/skein/internal/facts/roster/read"
	tomledit "github.com/npikall/toml-edit"
)

// AddTeam is src with [teams.<team>] put in at the end of the file, where
// toml-edit puts a new table. lead is "" for a team without one.
func AddTeam(src []byte, team string, share float64, lead string) ([]byte, error) {
	d, err := tomledit.Parse(string(src))
	if err != nil {
		return nil, err
	}
	if _, ok := d.Get(teamsTable, team); ok {
		return nil, fmt.Errorf("there is a [teams.%s] table already", team)
	}
	if err := d.Insert([]string{teamsTable, team, "share"}, share); err != nil {
		return nil, err
	}
	if lead != "" {
		if err := d.Insert([]string{teamsTable, team, leadKey}, lead); err != nil {
			return nil, err
		}
	}
	return []byte(d.String()), nil
}

// SetTeam is src with [teams.<team>]'s share and lead set, each where it is not
// zero, and its other keys as they are.
func SetTeam(src []byte, team string, share float64, lead string) ([]byte, error) {
	d, err := tomledit.Parse(string(src))
	if err != nil {
		return nil, err
	}
	if _, ok := d.Get(teamsTable, team); !ok {
		return nil, fmt.Errorf("there is no [teams.%s] table", team)
	}
	if share != 0 {
		if err := put(d, []string{teamsTable, team, "share"}, share); err != nil {
			return nil, err
		}
	}
	if lead != "" {
		if err := put(d, []string{teamsTable, team, leadKey}, lead); err != nil {
			return nil, err
		}
	}
	return []byte(d.String()), nil
}

// RemoveTeam is src without [teams.<team>]: its header, its keys, its
// tables and the comment that touches it from above.
func RemoveTeam(src []byte, team string) ([]byte, error) {
	d, err := tomledit.Parse(string(src))
	if err != nil {
		return nil, err
	}
	if err := d.Delete(teamsTable, team); err != nil {
		if errors.Is(err, tomledit.ErrNotFound) {
			return nil, fmt.Errorf("there is no [teams.%s] table", team)
		}
		return nil, err
	}
	doc, err := read.Parse("", read.Project, src)
	if err != nil {
		return nil, err
	}
	out := []byte(d.String())
	teams, _ := doc.Root.Get(teamsTable)
	if t, _ := teams.Table.Get(team); t.Table != nil && t.Table.Header {
		out = keepAbove(src, out, t.Table.Line)
	}
	return out, nil
}

// SetTop is src with the top-level key set to the bare value v, a number,
// the key's line kept where it is and its alignment with it.
func SetTop(src []byte, key, v string) ([]byte, error) {
	d, err := tomledit.Parse(string(src))
	if err != nil {
		return nil, err
	}
	if _, ok := d.Get(key); !ok {
		return nil, fmt.Errorf("%s has no top-level line", key)
	}
	var n any
	if i, err := strconv.ParseInt(v, 10, 64); err == nil {
		n = i
	} else if x, err := strconv.ParseFloat(v, 64); err == nil {
		n = x
	} else {
		return nil, fmt.Errorf("%s = %s: the value is not a number", key, v)
	}
	if err := d.Set([]string{key}, n); err != nil {
		return nil, err
	}
	return []byte(d.String()), nil
}

// ShareText is a share as skein.toml holds it: a float, so 1 is 1.0.
func ShareText(share float64) string {
	s := strconv.FormatFloat(share, 'f', -1, 64)
	if !strings.Contains(s, ".") {
		s += ".0"
	}
	return s
}
