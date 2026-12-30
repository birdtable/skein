// Package startctx reads what a start puts in an agent's context before any
// work, part by part, for skein agent brief --size: skein's brief and skills, which
// skein writes, and what the runtime says of its own (spec.ContextPart). A
// part's size is an estimate in tokens, its bytes over the roster's
// [brief] chars_per_token; a part that could not be read says so and is
// never counted as 0 (R5). Each part is read twice: before the roster's
// cuts (no plugins_enabled or skills_enabled, the brief at spec.BriefMax)
// and after them, as the agent starts. It names the keys that cut what is on.
package startctx

import (
	"bufio"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/domain/brief"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// The parts skein writes, as a person reads them, and the key that cuts the
// brief.
const (
	PartBrief  = "skein's brief"
	PartSkills = "skein's skills"
	CutBrief   = "[brief] max_chars"
)

// In is what a reading takes: the agent, skein's brief as its input (nil
// where it could not be gathered, with BriefWhy saying why, or that the
// roster did not render it where BriefWhy is empty) and the roster's
// cap on it, skein's skills by name as their SKILL.md, the runtime's reader
// (nil where the runtime has none) with the settings a start would pass it,
// and the roster's chars per token.
type In struct {
	Agent         string
	Brief         *brief.Input
	BriefMax      int
	BriefWhy      string
	Skills        map[string]string
	Runtime       spec.StartContextReader
	RuntimeName   string
	Settings      spec.SettingsSpec
	CharsPerToken int
}

// A Reading is the start context before the roster's cuts and after them,
// part by part in the same order.
type Reading struct {
	Before []spec.ContextPart `json:"before"`
	After  []spec.ContextPart `json:"after"`
}

// Read is the agent's start context before the roster's cuts and after.
func Read(in In) Reading {
	whole := in
	whole.BriefMax = spec.BriefMax
	whole.Settings.PluginsEnabled, whole.Settings.SkillsEnabled = nil, nil
	return Reading{Before: parts(whole), After: parts(in)}
}

// parts is the start context in, skein's parts first.
func parts(in In) []spec.ContextPart {
	b := spec.ContextPart{Name: PartBrief, Read: in.Brief != nil, Why: in.BriefWhy, Cut: CutBrief}
	if in.Brief == nil && b.Why == "" {
		b.Why = "skein could not render it from the roster"
	}
	if in.Brief != nil {
		limit := in.BriefMax
		if limit <= 0 {
			limit = spec.BriefMax
		}
		c := brief.Capped(*in.Brief, limit)
		b.Bytes = int64(len(c.Text))
		for _, d := range c.Dropped {
			b.Items = append(b.Items, fmt.Sprintf("%s (%d bytes cut)", d.Part, d.Bytes))
		}
	}
	skills := spec.ContextPart{Name: PartSkills, Read: true}
	for _, name := range slices.Sorted(maps.Keys(in.Skills)) {
		n, d := front(in.Skills[name])
		skills.Bytes += int64(len(n) + len(d))
		skills.Items = append(skills.Items, name)
	}
	out := []spec.ContextPart{b, skills}
	if in.Runtime == nil {
		return append(out, spec.ContextPart{Name: in.RuntimeName + "'s own parts", Why: "the runtime " + in.RuntimeName + " says nothing of its start context"})
	}
	return append(out, in.Runtime.StartContext(in.Settings)...)
}

// tokens is p's size in tokens, or unread.
func tokens(p spec.ContextPart, cpt int64) string {
	if !p.Read {
		return "unread"
	}
	return fmt.Sprint((p.Bytes + cpt - 1) / cpt)
}

// Lines are the reading as a person reads it: a row a part, its tokens
// before the roster's cuts and after, or unread, and the key that cuts it,
// then what is read in all, what each part holds, and what the roster could
// cut still.
func Lines(agent string, r Reading, charsPerToken int) []string {
	cpt := int64(max(charsPerToken, 1))
	out := []string{fmt.Sprintf("%s's start context, by part (a token is about %d bytes: [brief] chars_per_token):", agent, cpt), ""}
	out = append(out, strings.TrimRight(fmt.Sprintf("  %-26s %8s %8s  %s", "part", "before", "after", "cut by"), " "))
	var before, after int64
	unread := 0
	for i, p := range r.After {
		b := spec.ContextPart{Name: p.Name, Why: "not read before the cuts"}
		if i < len(r.Before) && r.Before[i].Name == p.Name {
			b = r.Before[i]
		}
		if p.Read && b.Read {
			before, after = before+b.Bytes, after+p.Bytes
		} else {
			unread++
		}
		why := ""
		if !p.Read {
			why = p.Why
		}
		out = append(out, strings.TrimRight(fmt.Sprintf("  %-26s %8s %8s  %-17s %s", p.Name, tokens(b, cpt), tokens(p, cpt), p.Cut, why), " "))
	}
	out = append(out, "", fmt.Sprintf("  read: about %d tokens before the roster's cuts, %d after", (before+cpt-1)/cpt, (after+cpt-1)/cpt))
	if unread > 0 {
		out[len(out)-1] += fmt.Sprintf("; %d parts unread, so the start context is more than that", unread)
	}
	var cuts []string
	for _, p := range r.After {
		if len(p.Items) > 0 {
			out = append(out, fmt.Sprintf("  %s: %s", p.Name, strings.Join(p.Items, ", ")))
		}
		if on := onItems(p.Items); p.Cut != "" && p.Cut != CutBrief && on > 0 {
			cuts = append(cuts, fmt.Sprintf("%s (%d of %s on)", p.Cut, on, p.Name))
		}
	}
	if len(cuts) > 0 {
		out = append(out, "  the roster could cut, in [runtime.<name>] of the agent or its kind: "+strings.Join(cuts, ", "))
	}
	return out
}

// onItems are how many of items a session would load.
func onItems(items []string) int {
	n := 0
	for _, it := range items {
		if !strings.HasSuffix(it, " (off)") {
			n++
		}
	}
	return n
}

// front is the name and description of a skill skein writes: the front
// matter's two lines, which are what the runtime lists of it.
func front(md string) (name, description string) {
	sc := bufio.NewScanner(strings.NewReader(md))
	if !sc.Scan() || sc.Text() != "---" {
		return "", ""
	}
	for sc.Scan() && sc.Text() != "---" {
		k, v, _ := strings.Cut(sc.Text(), ":")
		switch k {
		case "name":
			name = strings.TrimSpace(v)
		case "description":
			description = strings.TrimSpace(v)
		}
	}
	return name, description
}
