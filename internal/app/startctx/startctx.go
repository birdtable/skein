// Package startctx reads what a start puts in an agent's context before any
// work, part by part, for skein hook floor: skein's brief and skills, which
// skein writes, and what the runtime says of its own (spec.ContextPart). A
// part's size is an estimate in tokens, its bytes over the roster's
// [brief] chars_per_token; a part that could not be read says so and is
// never counted as 0 (R5). It names the roster keys that cut what is on.
package startctx

import (
	"bufio"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The parts skein writes, as a person reads them.
const (
	PartBrief  = "skein's brief"
	PartSkills = "skein's skills"
)

// In is what a reading takes: the agent, skein's brief ("" where it could
// not be read, with BriefWhy saying why), skein's skills by name as their
// SKILL.md, the runtime's reader (nil where the runtime has none) with the
// settings a start would pass it, and the roster's chars per token.
type In struct {
	Agent         string
	Brief         string
	BriefWhy      string
	Skills        map[string]string
	Runtime       spec.StartContextReader
	RuntimeName   string
	Settings      spec.SettingsSpec
	CharsPerToken int
}

// Read is the agent's start context, skein's parts first.
func Read(in In) []spec.ContextPart {
	brief := spec.ContextPart{Name: PartBrief, Bytes: int64(len(in.Brief)), Read: in.Brief != "", Why: in.BriefWhy}
	skills := spec.ContextPart{Name: PartSkills, Read: true}
	for _, name := range slices.Sorted(maps.Keys(in.Skills)) {
		n, d := front(in.Skills[name])
		skills.Bytes += int64(len(n) + len(d))
		skills.Items = append(skills.Items, name)
	}
	out := []spec.ContextPart{brief, skills}
	if in.Runtime == nil {
		return append(out, spec.ContextPart{Name: in.RuntimeName + "'s own parts", Why: "the runtime " + in.RuntimeName + " says nothing of its start context"})
	}
	return append(out, in.Runtime.StartContext(in.Settings)...)
}

// Lines are the reading as a person reads it: a row a part, its tokens or
// unread and the key that cuts it, then what is read in all, what each
// part holds, and what the roster could cut.
func Lines(agent string, parts []spec.ContextPart, charsPerToken int) []string {
	if charsPerToken < 1 {
		charsPerToken = 1
	}
	out := []string{fmt.Sprintf("%s's start context, by part (a token is about %d bytes: [brief] chars_per_token):", agent, charsPerToken), ""}
	out = append(out, strings.TrimRight(fmt.Sprintf("  %-26s %8s  %s", "part", "tokens", "cut by"), " "))
	var total int64
	unread := 0
	for _, p := range parts {
		tokens := "unread"
		if p.Read {
			tokens = fmt.Sprint((p.Bytes + int64(charsPerToken) - 1) / int64(charsPerToken))
			total += p.Bytes
		} else {
			unread++
		}
		why := ""
		if !p.Read {
			why = p.Why
		}
		out = append(out, strings.TrimRight(fmt.Sprintf("  %-26s %8s  %-16s %s", p.Name, tokens, p.Cut, why), " "))
	}
	out = append(out, "", fmt.Sprintf("  read: about %d tokens", (total+int64(charsPerToken)-1)/int64(charsPerToken)))
	if unread > 0 {
		out[len(out)-1] += fmt.Sprintf("; %d parts unread, so the start context is more than that", unread)
	}
	var cuts []string
	for _, p := range parts {
		if len(p.Items) > 0 {
			out = append(out, fmt.Sprintf("  %s: %s", p.Name, strings.Join(p.Items, ", ")))
		}
		if on := onItems(p.Items); p.Cut != "" && on > 0 {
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
