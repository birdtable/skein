package claude

// The parts a Claude start puts in its context before any work, as skein
// can read them: the plugins the home and folder know, which plugins_enabled
// cuts, the skills of the home, which skills_enabled cuts, and Claude's own
// tool definitions and system prompt, which are not published and so are
// unread (code.claude.com/docs/en/settings: "Claude Code's system prompt
// isn't published"). A plugin's own skills and text are its files, which
// skein does not read, so the plugins' size is unread too (R5).

import (
	"slices"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The parts' names, as a person reads them.
const (
	PartPlugins    = "plugins"
	PartHomeSkills = "skills in the config home"
	PartTools      = "tool definitions"
	PartPrompt     = "system prompt"
)

// startContext reads Claude's parts for a start under s.
type startContext struct{}

// StartContext is spec.StartContextReader's.
func (startContext) StartContext(s SettingsSpec) []spec.ContextPart {
	return []spec.ContextPart{pluginsPart(s), skillsPart(s),
		{Name: PartTools, Why: "Claude's own, not published"},
		{Name: PartPrompt, Why: "Claude's own, not published"}}
}

// pluginsPart is the plugins Claude knows for s, each marked off where
// plugins_enabled leaves it out. Their size is their own files', unread.
func pluginsPart(s SettingsSpec) spec.ContextPart {
	p := spec.ContextPart{Name: PartPlugins, Cut: "plugins_enabled", Why: "each plugin's skills and text are its own files, which skein does not read"}
	known, err := KnownPlugins(s.Home, s.Dir)
	if err != nil {
		p.Why = "the plugins Claude knows are unread: " + err.Error()
		return p
	}
	for _, id := range known {
		if s.PluginsEnabled != nil && !slices.Contains(s.PluginsEnabled, id) {
			id += " (off)"
		}
		p.Items = append(p.Items, id)
	}
	return p
}

// skillsPart is the home's skills, each listed by its name and description,
// those skills_enabled leaves out marked off and not counted.
func skillsPart(s SettingsSpec) spec.ContextPart {
	p := spec.ContextPart{Name: PartHomeSkills, Cut: "skills_enabled"}
	held, err := HomeSkills(s.Home)
	if err != nil {
		p.Why = err.Error()
		return p
	}
	p.Read = true
	for _, sk := range held {
		if !skillOn(s, sk.Name) {
			p.Items = append(p.Items, sk.Name+" (off)")
			continue
		}
		p.Items = append(p.Items, sk.Name)
		p.Bytes += int64(len(sk.Name) + len(sk.Description))
	}
	return p
}
