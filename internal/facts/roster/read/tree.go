package read

import (
	"errors"
	"fmt"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

// Tree is a roster's whole content with no schema: every table a map, every
// array a slice, for a reader that walks the file rather than reads its keys,
// the private-names list, which takes [r7] words skein.toml's own schema
// does not hold and a repo named in a table no reader knows. show
// names the file in an error, with the line go-toml/v2 points at.
func Tree(show string, src []byte) (map[string]any, error) { return decode(show, src) }

// decode is src's generic tree, and a syntax error as show:line.
func decode(show string, src []byte) (map[string]any, error) {
	var t map[string]any
	if err := toml.Unmarshal(src, &t); err != nil {
		if de, ok := errors.AsType[*toml.DecodeError](err); ok {
			row, _ := de.Position()
			return nil, fmt.Errorf("%s:%d: %s", show, row, strings.TrimPrefix(de.Error(), "toml: "))
		}
		return nil, fmt.Errorf("%s: %w", show, err)
	}
	return t, nil
}
