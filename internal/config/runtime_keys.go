package config

import (
	"fmt"
	stdmaps "maps"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/keyclass"
)

// The runtime's keys are the eight a runtime's own block holds
// ([runtime.<name>]): the permission mode, cross-session inbound, Remote
// Control, the runtime's browser extension, the plugins, plugins_enabled,
// skills_enabled and claude_ai_skills. A file sets them
// in the block and nowhere else, at the project's, a kind's or an agent's
// level; the old place is refused, never read. Once read they merge as every
// other key does.
func runtimeKeys() []string {
	return []string{keyMode, keyInbound, keyRemote, keyChrome, keyPlugins, keyPluginsEnabled, keySkillsEnabled, keyClaudeAISkills}
}

// isRuntimeKey is whether name is one of the runtime's keys.
func isRuntimeKey(name string) bool { return slices.Contains(runtimeKeys(), name) }

// blockSkip is what settings leaves out of a file's top level: its runtime
// table, which runtimeBlock reads. A plain runtime = "<name>" there is not a
// table, and settings refuses it as the roster's.
func blockSkip(m map[string]any) []string {
	if table(m, keyRuntime) == nil {
		return nil
	}
	return []string{keyRuntime}
}

// runtimeBlock adds to into the keys of the [runtime.<name>] tables at the
// top of m, one file's. Only a runtime skein knows has a table, and in a
// kind's or an agent's file the table holds nothing else: which runtime runs
// is the roster's.
func (t *Tree) runtimeBlock(into layer, m map[string]any, lv Level, s *source, owner string) []error {
	rt := table(m, keyRuntime)
	var errs []error
	for _, name := range sortedKeys(rt) {
		block, ok := rt[name].(map[string]any)
		if lv != Project && (!ok || !slices.Contains(formation.Runtimes, name)) {
			errs = append(errs, fmt.Errorf("%s:%d: [runtime] in this file holds [runtime.%s] only: which runtime runs is %s's",
				s.show, formation.LineOf(s.lines, keyRuntime+"."+name), strings.Join(formation.Runtimes, "], [runtime."), t.rosterShow()))
			continue
		}
		if !ok {
			continue // use, which the formation read
		}
		prefix := keyRuntime + "." + name + "."
		var others []string
		for k := range block {
			if !isRuntimeKey(k) {
				others = append(others, k)
			}
		}
		slices.Sort(others)
		for _, k := range others {
			line := formation.LineOf(s.lines, prefix+k)
			msg := fmt.Sprintf("%s is not a key of [runtime.%s]", k, name)
			near := suggest(k, runtimeKeys())
			if near != "" {
				msg += ". Did you mean " + near + "?"
			}
			if keyclass.Refused([]string{keyRuntime, name, k}, near) {
				errs = append(errs, fmt.Errorf("%s:%d: %s", s.show, line, msg))
				continue
			}
			t.unknown = append(t.unknown, Warning{File: s.show, Line: line, Msg: msg}) // read past (#1780)
		}
		l, more := t.settings(block, lv, s, prefix, owner, others...)
		errs = append(errs, more...)
		stdmaps.Copy(into, l)
	}
	return errs
}

// moved is the refusal of a runtime key written outside the block, naming
// where it goes.
func (t *Tree) moved(k string, lv Level, owner string) string {
	rt := t.Formation.RuntimeOf("")
	var to string
	switch lv {
	case Machine:
		return k + " is not this machine's to set: machine.toml holds limits and denies"
	case Kind:
		to = KindsDir + "/" + owner + ".toml"
	case Agent:
		to = AgentsDir + "/" + owner + ".toml"
	default:
		to = t.rosterShow()
	}
	return fmt.Sprintf("%s is now [runtime.%s] %s: write it under [runtime.%s] in %s and take it out here", k, rt, k, rt, to)
}
