package ledger

import (
	"slices"
	"strings"
)

// WithHookNeeds is l with HookNeeds set to programs: each named once, in
// order, with the blanks left out. A start whose repo's hooks need nothing
// missing passes none, and its line is as it was.
func WithHookNeeds(l Line, programs []string) Line {
	var out []string
	for _, p := range programs {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	slices.Sort(out)
	l.HookNeeds = strings.Join(slices.Compact(out), ", ")
	return l
}
