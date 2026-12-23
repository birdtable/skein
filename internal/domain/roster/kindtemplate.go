package roster

import (
	"bytes"
	"fmt"
	"slices"
)

// KindTemplate is the kinds/<kind>.toml add writes for a kind the roster
// declares in no file: starter, the bytes of skein's own starter of that
// name, or a blank one where skein has none and starter is nil.
func KindTemplate(kind string, starter []byte) []byte {
	if starter != nil {
		return starter
	}
	return blankKind(kind)
}

// blankKind is the file for a kind with no starter: every key it may set,
// commented, so a person fills in only what differs.
func blankKind(kind string) []byte {
	var b, block bytes.Buffer
	fmt.Fprintf(&b, "# The %s kind: what every %s agent runs with. Uncomment what differs from skein.toml's [defaults].\n", kind, kind)
	for _, k := range Keys() {
		if !slices.Contains(k.Levels, LevelKind) || k.KindOnly() {
			continue
		}
		to := &b
		if IsRuntimeKey(k.Name) {
			to = &block
		}
		fmt.Fprintf(to, "# %s =\n", k.Name)
	}
	fmt.Fprintf(&b, "\n[runtime.%s]\n%s", Runtimes[0], block.String())
	return b.Bytes()
}
