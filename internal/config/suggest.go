package config

// check --suggest: the single-file roster split into its files, every
// agent's effective config unchanged. It writes nothing: a person
// reads it, writes the files and runs check again.

import (
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/formation"
)

// A Split is the suggestion: the files to write and the cards to move.
type Split struct {
	Files []SplitFile `json:"files"`
	Moves []Move      `json:"moves"`
}

// SplitFile is one file to write, by its path in the roster repo.
type SplitFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

// Move is a card that becomes a kind's or an agent's Markdown file.
type Move struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// Suggest is the split of the tree's [[agent]] and [[kind]] blocks: what
// every agent of a kind sets alike goes to kinds/<kind>.toml, what every
// kind sets alike to [defaults], the rest to agents/<name>.toml, and the
// roster to one line an agent. ok is false when there is nothing to split.
func (t *Tree) Suggest() (Split, bool) {
	hasKindBlocks := slices.ContainsFunc(t.Kinds(), func(k string) bool { return t.kinds[k].legacy })
	hasBlocks := slices.ContainsFunc(t.Formation.Agents, func(a formation.Agent) bool { return !a.Entry() })
	if !hasBlocks && !hasKindBlocks {
		return Split{}, false
	}
	kinds := map[string]layer{}  // the suggested kinds/<kind>.toml
	agents := map[string]layer{} // the suggested agents/<name>.toml
	var order []string           // kinds, in the order the roster first names them
	note := func(k string) {
		if !slices.Contains(order, k) {
			order = append(order, k)
		}
	}
	for _, a := range t.Formation.Agents {
		note(a.Role)
	}
	for _, name := range t.Kinds() {
		if !t.kinds[name].builtin {
			kinds[name] = clone(t.kinds[name].layer)
			note(name)
		}
	}
	for _, kind := range order {
		t.gather(kind, kinds, agents)
	}
	defaults := hoist(clone(t.projectL), kinds, order)
	var sp Split
	sp.Files = append(sp.Files, SplitFile{Path: t.rosterShow(), Content: t.roster(defaults)})
	for _, kind := range order {
		_, starter := Starter(kind)
		switch {
		case len(kinds[kind]) > 0:
			sp.Files = append(sp.Files, SplitFile{Path: KindsDir + "/" + kind + ".toml", Content: render(kinds[kind])})
		case starter:
			// An empty file replaces the starter, which the blocks never took.
			sp.Files = append(sp.Files, SplitFile{Path: KindsDir + "/" + kind + ".toml",
				Content: "# Replaces skein's starter " + kind + ": these agents never took its values.\n"})
		}
	}
	for _, a := range t.Formation.Agents {
		if len(agents[a.Name]) > 0 {
			sp.Files = append(sp.Files, SplitFile{Path: AgentsDir + "/" + a.Name + ".toml", Content: render(agents[a.Name])})
		}
	}
	sp.Moves = t.cardMoves(order)
	return sp, true
}

// gather moves to kind's file what every agent of it sets alike, and
// leaves the rest with each agent.
func (t *Tree) gather(kind string, kinds, agents map[string]layer) {
	of := t.ofKind(kind)
	if kinds[kind] == nil {
		kinds[kind] = clone(t.kindLayer(kind))
	}
	for _, k := range t.commonKeys(of) {
		v := t.agents[of[0]][k]
		if have, ok := kinds[kind][k]; ok && !reflect.DeepEqual(have.v, v.v) {
			continue
		}
		kinds[kind][k] = v
		for _, n := range of {
			if agents[n] == nil {
				agents[n] = clone(t.agents[n])
			}
			delete(agents[n], k)
		}
	}
	for _, n := range of {
		if agents[n] == nil {
			agents[n] = clone(t.agents[n])
		}
	}
}

// hoist moves to defaults what every kind of order sets alike, and returns
// defaults.
func hoist(defaults layer, kinds map[string]layer, order []string) layer {
	for _, k := range keysOf(kinds) {
		def, _ := keyNamed(k)
		if slices.Equal(def.levels, kOnly) || len(order) < 2 {
			continue
		}
		v, ok := kinds[order[0]][k]
		alike := ok
		for _, kind := range order[1:] {
			w, ok := kinds[kind][k]
			alike = alike && ok && reflect.DeepEqual(v.v, w.v)
		}
		if _, set := defaults[k]; !alike || set {
			continue
		}
		defaults[k] = v
		for _, kind := range order {
			delete(kinds[kind], k)
		}
	}
	return defaults
}

// kindLayer is a kind's own file's values, nil for a kind with none or a
// starter, which an [[agent]] block's role never took.
func (t *Tree) kindLayer(kind string) layer {
	if k := t.kinds[kind]; k != nil && !k.builtin {
		return k.layer
	}
	return nil
}

// commonKeys are the settings every one of names sets alike.
func (t *Tree) commonKeys(names []string) []string {
	if len(names) == 0 {
		return nil
	}
	var out []string
	for _, k := range sortedKeys(t.agents[names[0]]) {
		v := t.agents[names[0]][k]
		alike := true
		for _, n := range names[1:] {
			w, ok := t.agents[n][k]
			alike = alike && ok && reflect.DeepEqual(v.v, w.v)
		}
		if alike {
			out = append(out, k)
		}
	}
	return out
}

// cardMoves are the cards that become Markdown files: a kind's, or one its
// agents share, to kinds/<kind>.md, and any other to agents/<name>.md.
func (t *Tree) cardMoves(order []string) []Move {
	var out []Move
	for _, kind := range order {
		k := t.kinds[kind]
		kindCard := ""
		if k != nil && k.legacy && k.card != "" {
			kindCard = k.card
			out = append(out, Move{From: k.card, To: KindsDir + "/" + kind + ".md"})
		}
		of := t.ofKind(kind)
		shared := len(of) > 0 && kindCard == ""
		for _, n := range of {
			shared = shared && t.cards[n] != "" && t.cards[n] == t.cards[of[0]]
		}
		if shared {
			out = append(out, Move{From: t.cards[of[0]], To: KindsDir + "/" + kind + ".md"})
			continue
		}
		for _, n := range of {
			if c := t.cards[n]; c != "" {
				out = append(out, Move{From: c, To: AgentsDir + "/" + n + ".md"})
			}
		}
	}
	return out
}

// roster is the new skein.toml: the project's keys as they were, the
// project's [defaults], and one line an agent.
func (t *Tree) roster(defaults layer) string {
	f := t.Formation
	var b strings.Builder
	top := [][2]string{{"project", show(f.Project)}, {"skein", show(f.Skein)}, {"launcher", show(f.Launcher)}}
	// A [runtime.<name>] table below rules out the plain runtime key.
	hasBlock := runtimeLines(defaults) != nil
	if f.Runtime != "" && !hasBlock {
		top = append(top, [2]string{keyRuntime, show(f.Runtime)})
	}
	top = append(top, [2]string{"cap", show(f.Cap)})
	if f.Home != "" {
		top = append(top, [2]string{"home", show(f.Home)})
	}
	if f.Standdown != "" {
		top = append(top, [2]string{"standdown", show(f.Standdown)})
	}
	b.WriteString(aligned(top))
	if f.Phase != nil {
		fmt.Fprintf(&b, "\n[phase]\n%s", aligned([][2]string{{"repo", show(f.Phase.Repo)}, {"file", show(f.Phase.File)}}))
	}
	for _, name := range sortedKeys(f.Teams) {
		tm := f.Teams[name]
		kv := [][2]string{{"share", fmt.Sprint(tm.Share)}}
		if tm.Lead != "" {
			kv = append(kv, [2]string{"lead", show(tm.Lead)})
		}
		if r := tm.Runs; r != nil {
			kv = append(kv, [2]string{"runs", fmt.Sprintf("{ repo = %s, dir = %s }", show(r.Repo), show(r.Folder()))})
		}
		fmt.Fprintf(&b, "\n[teams.%s]\n%s", name, aligned(kv))
	}
	if plain := plainLines(defaults); len(plain) > 0 {
		fmt.Fprintf(&b, "\n[defaults]\n%s", aligned(plain))
	}
	if hasBlock {
		if f.Runtime != "" {
			fmt.Fprintf(&b, "\n[runtime]\nuse = %s\n", show(f.Runtime))
		}
		fmt.Fprintf(&b, "\n[runtime.%s]\n%s", f.RuntimeOf(""), aligned(runtimeLines(defaults)))
	}
	b.WriteString("\n[agents]\n")
	width := 0
	for _, a := range f.Agents {
		width = max(width, len(a.Name))
	}
	for _, a := range f.Agents {
		parts := []string{"kind = " + show(a.Role)}
		add := func(k, v string) {
			if v != "" {
				parts = append(parts, k+" = "+show(v))
			}
		}
		add("team", a.Team)
		add("reports_to", a.ReportsTo)
		add("repo", a.Repo)
		if a.Worktree != a.Name {
			add("worktree", a.Worktree)
		}
		add("dir", a.Dir)
		if t.rosterStart[a.Name] {
			add(keyStart, a.Start) // a kind's start stays in its file
		}
		add("summary", a.Summary)
		fmt.Fprintf(&b, "%-*s = { %s }\n", width, a.Name, strings.Join(parts, ", "))
	}
	return b.String()
}

// render is a layer as TOML lines, in config show's key order, the runtime's
// keys in their block after the others.
func render(l layer) string {
	out := aligned(plainLines(l))
	if block := runtimeLines(l); block != nil {
		if out != "" {
			out += "\n"
		}
		out += fmt.Sprintf("[runtime.%s]\n%s", formation.Runtimes[0], aligned(block))
	}
	return out
}

func plainLines(l layer) [][2]string   { return linesOf(l, false) }
func runtimeLines(l layer) [][2]string { return linesOf(l, true) }

func linesOf(l layer, runtime bool) [][2]string {
	var kv [][2]string
	for _, def := range keys {
		if v, ok := l[def.name]; ok && isRuntimeKey(def.name) == runtime {
			kv = append(kv, [2]string{def.name, show(v.v)})
		}
	}
	return kv
}

func aligned(kv [][2]string) string {
	width := 0
	for _, p := range kv {
		width = max(width, len(p[0]))
	}
	var b strings.Builder
	for _, p := range kv {
		fmt.Fprintf(&b, "%-*s = %s\n", width, p[0], p[1])
	}
	return b.String()
}

func clone(l layer) layer {
	out := layer{}
	for k, v := range l {
		out[k] = v
	}
	return out
}

func keysOf(m map[string]layer) []string {
	seen := map[string]bool{}
	for _, l := range m {
		for k := range l {
			seen[k] = true
		}
	}
	return sortedKeys(seen)
}
