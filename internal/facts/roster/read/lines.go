package read

// The key-line reader is the leaf kernel/tomllines: one walk of go-toml's
// parser, shared with the machine file's adapter, which hands it to config
// through spec.ConfigFiles. These are the names this package's readers use.

import "github.com/birdtable/skein/internal/kernel/tomllines"

// keyLines are src's lines as this package's readers tell them: each path a
// header or a key=value names whole, and no other.
func keyLines(src []byte) map[string]int { return tomllines.LinesOf(src).Named() }

// lineOf is tomllines.LineOf, as the readers call it.
func lineOf(lines map[string]int, path string) int { return tomllines.LineOf(lines, path) }

// join is a key's dotted path under table.
func join(table, key string) string {
	if table == "" {
		return key
	}
	return table + "." + key
}
