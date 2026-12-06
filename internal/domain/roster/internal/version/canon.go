package version

import (
	"bytes"
	"cmp"
	"encoding/json"
	"slices"
)

// Canonical is the parts' canonical form: sorted by kind, then name, level,
// digest, mode and value digest, as one JSON array with every field of every
// part written, "" included, in Part's order and with no HTML escaping. It is
// nil only if encoding/json fails, which parts of strings never make it do.
func Canonical(parts []Part) []byte {
	ps := slices.Clone(parts)
	slices.SortFunc(ps, func(a, b Part) int {
		return cmp.Or(
			cmp.Compare(a.Kind, b.Kind),
			cmp.Compare(a.Name, b.Name),
			cmp.Compare(a.Level, b.Level),
			cmp.Compare(a.Digest, b.Digest),
			cmp.Compare(a.Mode, b.Mode),
			cmp.Compare(a.ValueDigest, b.ValueDigest),
		)
	})
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(ps); err != nil {
		return nil
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
}
