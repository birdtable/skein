package read

import "github.com/birdtable/skein/internal/kernel/tomllines"

// Tree is a roster's whole content with no schema: every table a map, every
// array a slice, for a reader that walks the file rather than reads its keys,
// the private-names list, which takes [r7] words skein.toml's own schema
// does not hold and a repo named in a table no reader knows. show
// names the file in an error, with the line go-toml/v2 points at.
func Tree(show string, src []byte) (map[string]any, error) { return tomllines.Tree(show, src) }
