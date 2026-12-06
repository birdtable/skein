// Package ids holds the three version ids of 11.3, each a pure function of
// what it names: config_version, one agent's configuration; roster_version,
// the project's, every agent's config_version with the project-level rules
// and hooks; and template_version, the template's own at copy time. Each is
// the first version.IDLen hex characters of the sha256 of a canonical form,
// so a before-and-after comparison joins on it.
package ids

import (
	"crypto/sha256"
	"encoding/hex"

	"github.com/birdtable/skein/internal/domain/roster/internal/version"
)

// KindAgent is the part of a roster that is one agent: its name and its
// config_version, as the part's Name and Digest.
const KindAgent version.Kind = "agent"

// A Project is what a roster holds beside its agents: the rules and hooks
// set at the project's level. Both are empty until they have a source, and
// an empty one is hashed as its empty part, so the id keeps one shape.
type Project struct {
	Rules []version.Rule
	Hooks []version.Hook
}

// ConfigVersion is one agent's config_version: version.ID of its inputs.
func ConfigVersion(in version.Inputs) string { return version.ID(in) }

// RosterVersion is the project's roster_version: every agent by its name
// and config_version, with p's rules and hooks. An agent's name is kept, so
// two agents of one configuration are two parts and a roster that adds one
// is another id; the order agents come in is not.
func RosterVersion(agents map[string]version.Inputs, p Project) string {
	ps := make([]version.Part, 0, len(agents)+len(p.Rules)+len(p.Hooks)+2)
	for name, in := range agents {
		ps = append(ps, version.Part{Kind: KindAgent, Name: name, Digest: ConfigVersion(in)})
	}
	if len(p.Hooks) == 0 {
		ps = append(ps, version.Part{Kind: version.KindHook})
	}
	for _, h := range p.Hooks {
		ps = append(ps, version.Part{Kind: version.KindHook, Name: h.Name, Digest: h.Digest, Mode: h.Mode})
	}
	if len(p.Rules) == 0 {
		ps = append(ps, version.Part{Kind: version.KindRule})
	}
	for _, r := range p.Rules {
		ps = append(ps, version.Part{Kind: version.KindRule, Name: r.Key, Level: r.Level, ValueDigest: r.ValueDigest})
	}
	return id(ps)
}

// TemplateVersion is the template_version of t, the template a roster was
// copied from: its name, digest and version as the template part of a
// config_version holds them. With no template, nil, it is the id of the
// empty template part.
func TemplateVersion(t *version.Template) string {
	return id([]version.Part{templatePart(t)})
}

// templatePart is t as config_version's template part: version.Parts' own,
// so the two never disagree on what a template is.
func templatePart(t *version.Template) version.Part {
	for _, p := range version.Parts(version.Inputs{Template: t}) {
		if p.Kind == version.KindTemplate {
			return p
		}
	}
	return version.Part{Kind: version.KindTemplate}
}

func id(ps []version.Part) string {
	sum := sha256.Sum256(version.Canonical(ps))
	return hex.EncodeToString(sum[:])[:version.IDLen]
}
