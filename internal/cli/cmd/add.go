package cmd

// add, one agent into the roster: a line under [agents], and its kind's
// file from a template when the project has none. A dry
// run under --dry-run (R1). It starts nothing: skein up does.

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/facts/roster/edit"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// AddOptions are add's arguments and flags.
type AddOptions struct {
	File string
	Name string
	Kind string
	// Repo is where it works, "" for the first agent's repo.
	Repo string
	// Team is a team the roster has, "" for none.
	Team string
	// ReportsTo is its parent, "" for its team's lead, or the operator.
	ReportsTo string
	// Model, Effort and Context are the agent's own settings, written to
	// agents/<name>.toml when given (0 Context for none).
	Model, Effort string
	Context       int
	// Summary and Start are its roster line's: what it is responsible for,
	// and "on-demand" for an agent that waits for a note.
	Summary, Start string
}

var agentName = regexp.MustCompile(`^[a-z][a-z0-9-]{0,39}$`)

// Add adds o.Name to the roster as an agent of o.Kind.
func Add(d paths.Dirs, o AddOptions) int { //nolint:gocognit // as on main; the signature only takes the run's Dirs
	t, code := loadTree(d, o.File)
	if t == nil {
		return code
	}
	f := t.Formation
	ui.Fleet.Store(f.Project)
	if why := addRefusal(t, o); why != "" {
		return ending.As(ending.Usage, ui.Die("%s", why))
	}
	repo, to := o.Repo, o.ReportsTo
	if repo == "" && len(f.Agents) > 0 {
		repo = f.Agents[0].Repo
	}
	if repo == "" {
		return ending.As(ending.Usage, ui.Die("%s has no agent to take a repo from: give --repo owner/name", ui.Name(o.File)))
	}
	if to == "" && o.Team != "" && f.Teams[o.Team].Lead != o.Name {
		to = f.Teams[o.Team].Lead
	}
	settings, why := agentSettings(o)
	if why != "" {
		return ending.As(ending.Usage, ui.Die("%s", why))
	}
	line := entryLine(o, to, repo)
	src, err := os.ReadFile(o.File)
	if err != nil {
		return ending.As(ending.Failed, ui.Die("could not read %s: %v", ui.Name(o.File), err))
	}
	next := insertEntry(src, line)
	if _, err := rostertree.ParseRoster(o.File, next); err != nil {
		return ending.As(ending.Failed, ui.Die("%s with %s added does not pass check: %v", ui.Name(o.File), o.Name, err))
	}
	kindFile := kindFileFor(t, o.Kind)

	con.Change("add %s to %s  %s", o.Name, t.Formation.Name(), strings.TrimSpace(line))
	planKindFile(kindFile, o.Kind)
	agentFile := filepath.Join(t.Dir(), formation.AgentsDir, o.Name+".toml")
	if settings != "" {
		con.Change("write %s/%s.toml  %s", formation.AgentsDir, o.Name, strings.ReplaceAll(strings.TrimSpace(settings), "\n", ", "))
	}
	if n := len(f.Agents) + 1; n > f.Cap {
		ui.Warn("%d agents and cap %d in %s: the rest wait their turn, or raise the cap", n, f.Cap, t.Formation.Name())
	}
	if con.DryRun() {
		return dryRan("nothing written")
	}
	if code := writeKindFile(kindFile, o.Kind); code != 0 {
		return code
	}
	if settings != "" {
		if err := os.MkdirAll(filepath.Dir(agentFile), 0o750); err != nil {
			return ui.Die("could not make %s: %v", formation.AgentsDir, err)
		}
		if err := edit.Create(agentFile, []byte(settings)); err != nil {
			return ui.Die("could not write %s: %v", ui.Name(agentFile), err)
		}
	}
	if err := edit.Save(o.File, next); err != nil {
		// the agent's file is this command's own (a file there refused the
		// add), so a roster that did not take it leaves nothing behind
		if settings != "" {
			_ = os.Remove(agentFile) //nolint:errcheck // the roster's error is the one told
		}
		return ui.Die("could not write %s: %v", ui.Name(o.File), err)
	}
	return ui.End(ui.Done(fmt.Sprintf("added %s, %s %s; %s starts it", o.Name, article(o.Kind), o.Kind, names.Expand(names.Tool+" {start} "+o.Name+""))))
}

// addRefusal is why o can't be added, "" when it can.
func addRefusal(t *roster.Tree, o AddOptions) string {
	f := t.Formation
	switch {
	case !agentName.MatchString(o.Name) || o.Name == formation.Operator:
		return fmt.Sprintf("%q is not a name skein can give a session: lower case letters, digits and -", o.Name)
	case slices.Contains(t.Agents(), o.Name):
		return fmt.Sprintf("%s is in the roster already", o.Name)
	case !agentName.MatchString(o.Kind):
		return fmt.Sprintf("--kind %q is not a kind's name: lower case letters, digits and -. %s lists the kinds there are", o.Kind, names.Tool+" "+names.Kind)
	}
	if !t.HasKindFile(o.Kind) {
		for _, a := range f.Agents {
			if !a.Entry() && a.Role == o.Kind {
				return fmt.Sprintf("%s's [[agent]] block has the role %s, and a new %s/%s.toml would change its config: write it as an [agents] line first",
					a.Name, o.Kind, formation.KindsDir, o.Kind)
			}
		}
	}
	if _, err := os.Stat(filepath.Join(t.Dir(), formation.AgentsDir, o.Name+".toml")); err == nil && (o.Model != "" || o.Effort != "" || o.Context != 0) {
		return fmt.Sprintf("%s/%s.toml is there already: edit it, or leave --model, --effort and --context out", formation.AgentsDir, o.Name)
	}
	if _, ok := f.Teams[o.Team]; o.Team != "" && !ok {
		return fmt.Sprintf("there is no [teams.%s] in %s: add the team first", o.Team, t.Formation.Name())
	}
	if o.ReportsTo != "" && o.ReportsTo != formation.Operator && !slices.Contains(t.Agents(), o.ReportsTo) {
		return fmt.Sprintf("--reports-to %s is not an agent in the roster", o.ReportsTo)
	}
	return ""
}

// entryLine is the agent's line under [agents].
func entryLine(o AddOptions, to, repo string) string {
	parts := []string{fmt.Sprintf("kind = %q", o.Kind)}
	if o.Team != "" {
		parts = append(parts, fmt.Sprintf("team = %q", o.Team))
	}
	if to != "" {
		parts = append(parts, fmt.Sprintf("reports_to = %q", to))
	}
	parts = append(parts, fmt.Sprintf("repo = %q", repo))
	if o.Start != "" {
		parts = append(parts, fmt.Sprintf("start = %q", o.Start))
	}
	if o.Summary != "" {
		parts = append(parts, fmt.Sprintf("summary = %q", o.Summary))
	}
	return fmt.Sprintf("%s = { %s }\n", o.Name, strings.Join(parts, ", "))
}

// agentSettings is the body of agents/<name>.toml for the settings o gives,
// "" for none, or why one is wrong, by the keys table check reads.
func agentSettings(o AddOptions) (body, why string) {
	var b strings.Builder
	for _, kv := range []struct {
		key string
		val any
		set bool
	}{{"model", o.Model, o.Model != ""}, {"effort", o.Effort, o.Effort != ""}, {"context", int64(o.Context), o.Context != 0}} {
		if !kv.set {
			continue
		}
		if why := roster.CheckSetting(kv.key, kv.val); why != "" {
			return "", fmt.Sprintf("--%s: %s", kv.key, why)
		}
		if s, ok := kv.val.(string); ok {
			fmt.Fprintf(&b, "%s = %q\n", kv.key, s)
		} else {
			fmt.Fprintf(&b, "%s = %v\n", kv.key, kv.val)
		}
	}
	return b.String(), ""
}

// insertEntry is src with line at the end of its [agents] table, or with a
// new [agents] table at the end when it has none.
func insertEntry(src []byte, line string) []byte {
	lines := strings.SplitAfter(string(src), "\n")
	start := -1
	for i, l := range lines {
		if strings.TrimSpace(l) == "[agents]" {
			start = i
		}
	}
	if start < 0 {
		s := string(src)
		if s != "" && !strings.HasSuffix(s, "\n") {
			s += "\n"
		}
		return []byte(s + "\n[agents]\n" + line)
	}
	end := start + 1
	for i := start + 1; i < len(lines); i++ {
		t := strings.TrimSpace(lines[i])
		if strings.HasPrefix(t, "[") {
			break
		}
		if t != "" && !strings.HasPrefix(t, "#") {
			end = i + 1
		}
	}
	if end > 0 && !strings.HasSuffix(lines[end-1], "\n") {
		lines[end-1] += "\n"
	}
	out := append(slices.Clone(lines[:end]), line)
	return []byte(strings.Join(append(out, lines[end:]...), ""))
}

// kindFileFor is the kinds/<kind>.toml add or team writes for kind, "" when
// the project declares the kind already or the file is there.
func kindFileFor(t *roster.Tree, kind string) string {
	path := filepath.Join(t.Dir(), formation.KindsDir, kind+".toml")
	if t.HasKindFile(kind) {
		return ""
	}
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		return ""
	}
	return path
}

// planKindFile says the kind's file is written, and from what.
func planKindFile(path, kind string) {
	if path == "" {
		return
	}
	from := "a blank template"
	if _, ok := rostertree.Starter(kind); ok {
		from = "skein's starter " + kind
	}
	con.Change("write %s/%s.toml  from %s, to change as the fleet needs", formation.KindsDir, kind, from)
}

// writeKindFile writes the kind's file at path, when there is one to write.
func writeKindFile(path, kind string) int {
	if path == "" {
		return 0
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return ui.Die("could not make %s: %v", formation.KindsDir, err)
	}
	starter, _ := rostertree.Starter(kind) // nil where skein has none, and a blank file is written
	if err := edit.Create(path, roster.KindTemplate(kind, starter)); err != nil {
		return ui.Die("could not write %s: %v", ui.Name(path), err)
	}
	return 0
}

// article is a or an before word, as it is said: an e2e, a builder.
func article(word string) string {
	if word != "" && strings.ContainsRune("aeiou", rune(word[0])) {
		return "an"
	}
	return "a"
}
