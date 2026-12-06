package config

import "slices"

// Uses is every launcher and every runtime the roster's agents and kinds
// run under, the project's own first, each once: what doctor --edges reads
// as the adapters the roster names (#2509).
func (t *Tree) Uses() (launchers, runtimes []string) {
	add := func(to *[]string, name string) {
		if name != "" && !slices.Contains(*to, name) {
			*to = append(*to, name)
		}
	}
	add(&launchers, t.Formation.Launcher)
	add(&runtimes, t.Formation.RuntimeOf(""))
	for _, n := range slices.Concat(t.Agents(), t.Kinds()) {
		if e, err := t.Resolve(n); err == nil {
			add(&launchers, e.LauncherOr(t.Formation.Launcher))
			add(&runtimes, e.Runtime)
		}
	}
	return launchers, runtimes
}
