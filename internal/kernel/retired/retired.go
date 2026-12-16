// Package retired is the one table of the names 0.5 retires: commands,
// flags, environment variables and skein.toml keys, each beside what
// replaces it.
//
// The refusals, the help's "Renamed in 0.5" block and `skein fleet check`
// read this table and word nothing themselves, so the three never disagree.
// A name leaves internal/kernel/names only with its row here, which
// TestEveryNameNamesLeftIsHere holds.
//
// The old names are frozen, written as they were typed in 0.4. The new ones
// are written as they are typed in 0.5 (the noun-first map the operator
// approved on 10 Dec), and a later rename of a new name changes its row here.
package retired

import "strings"

// Kind is what sort of name a row retires.
type Kind string

// The four sorts of name 0.5 retires.
const (
	Command Kind = "command"     // a command, or a command's form, typed after skein
	Flag    Kind = "flag"        // a flag, alone or after the command that took it
	Env     Kind = "environment" // an environment variable skein reads
	Key     Kind = "config key"  // a key in skein.toml
)

// Reason is the reason token every refusal of a retired name gives.
const Reason = "renamed"

// Exit is the exit code a refused name ends with: 2, a usage error.
const Exit = 2

// A Name is one row: what 0.4 called it and what 0.5 does.
type Name struct {
	Kind Kind
	// Old is the name as 0.4 took it: a command's words ("projects add"),
	// a flag alone ("--project") or after its command ("init --project"),
	// a variable or a key. A word in angle brackets is any one word.
	Old string
	// New is what replaces it, typed as 0.5 takes it, "" when nothing does.
	New string
	// Note is the few words New alone does not say, "" when it says it all.
	Note string
	// Warns is true for a name read for one release with a warning, not
	// refused: --apply (decision 4) and skein.toml's project key.
	Warns bool
}

// The 0.5 forms more than one row names.
const (
	fleetStart = "fleet start"
	fleetStop  = "fleet stop"
	agentShow  = "agent show"
	agentDiff  = "agent diff"
	fleetInit  = "fleet init"
)

// rows is the table, by kind, each kind in the order the rename's map gives.
var rows = []Name{ //nolint:gochecknoglobals // the one table, read through All, Find and Typed
	// Commands: the noun-first map.
	{Kind: Command, Old: "up", New: fleetStart},
	{Kind: Command, Old: "down", New: fleetStop},
	{Kind: Command, Old: "plan", New: "fleet start -n"},
	{Kind: Command, Old: "status", New: "agent", Note: "or skein fleet show for the overview"},
	{Kind: Command, Old: "status --others", New: "agent --unmanaged"},
	{Kind: Command, Old: "ps", New: "agent"},
	{Kind: Command, Old: "start <name>", New: "agent start <name>"},
	{Kind: Command, Old: "stop <name>", New: "agent stop <name>"},
	{Kind: Command, Old: "park", New: "agent pause"},
	{Kind: Command, Old: "open", New: "agent attach"},
	{Kind: Command, Old: "send", New: "agent send"},
	{Kind: Command, Old: "release", New: "agent send --held"},
	{Kind: Command, Old: "run", New: "agent run"},
	{Kind: Command, Old: "adopt", New: "agent import --as"},
	{Kind: Command, Old: "add", New: "agent add"},
	{Kind: Command, Old: "remove", New: "agent remove"},
	{Kind: Command, Old: "rename", New: "agent rename"},
	{Kind: Command, Old: "config", New: agentShow},
	{Kind: Command, Old: "config show", New: agentShow},
	{Kind: Command, Old: "config diff", New: agentDiff},
	{Kind: Command, Old: "config --diff", New: agentDiff},
	{Kind: Command, Old: "hook floor", New: "agent brief"},
	{Kind: Command, Old: "lead <name> --team", New: "team update --lead"},
	{Kind: Command, Old: "team <team>", New: "team update <team> --lead"},
	{Kind: Command, Old: "check", New: "fleet check"},
	{Kind: Command, Old: "setup", New: fleetInit},
	{Kind: Command, Old: "projects", New: "fleet list"},
	{Kind: Command, Old: "projects add", New: fleetInit},
	{Kind: Command, Old: "projects forget", New: "fleet remove"},
	{Kind: Command, Old: "report", New: "fleet report"},
	{Kind: Command, Old: "usage", New: "fleet usage"},
	{Kind: Command, Old: "ledger", New: "fleet history"},
	{Kind: Command, Old: "verify", New: "fleet history --check"},
	{Kind: Command, Old: "wait", New: "ci notify"},
	{Kind: Command, Old: "proven", New: "ci show"},
	{Kind: Command, Old: "log now", New: "runlog add"},
	{Kind: Command, Old: "view", New: "web open"},
	{Kind: Command, Old: "tui", New: "", Note: "skein alone opens the app"},
	{Kind: Command, Old: "backup", New: "data backup"},
	{Kind: Command, Old: "restore", New: "data restore"},
	{Kind: Command, Old: "export", New: "data export"},

	// Flags: the approved names of the 0.5 command line's fixed meanings.
	{Kind: Flag, Old: "--project", New: "--fleet"},
	{Kind: Flag, Old: "--apply", New: "", Note: "a command acts, and -n previews", Warns: true},
	{Kind: Flag, Old: "up --watch", New: fleetStart, Note: "the Engine runs the rounds"},
	{Kind: Flag, Old: "up --watch-binary", New: "", Note: "a candidate binary never runs the rounds"},
	{Kind: Flag, Old: "init --project", New: "init --name"},
	{Kind: Flag, Old: "init --team", New: "init --agents"},
	{Kind: Flag, Old: "wait --for", New: "ci notify --timeout"},
	{Kind: Flag, Old: "export --name", New: "data export --to"},
	{Kind: Flag, Old: "restore --machine", New: "data restore --machine-db"},
	{Kind: Flag, Old: "engine worker --fleet", New: "engine worker --roster"},
	{Kind: Flag, Old: "engine stop --park-first", New: "engine stop --with-agents"},
	{Kind: Flag, Old: "start --all", New: fleetStart},
	{Kind: Flag, Old: "stop --all", New: fleetStop},

	// Environment and config.
	{Kind: Env, Old: "SKEIN_PROJECT", New: "SKEIN_FLEET"},
	{Kind: Key, Old: "project", New: "fleet", Warns: true},
}

// All is every row, in the table's order. The slice is a copy.
func All() []Name {
	return append([]Name(nil), rows...)
}

// Find is the row that retires old as a kind, and whether there is one.
// old is written as the row's Old is: Find(Flag, "init --project").
func Find(kind Kind, old string) (Name, bool) {
	for _, r := range rows {
		if r.Kind == kind && r.Old == old {
			return r, true
		}
	}
	return Name{}, false
}

// Typed is the command row the typed words start with, the longest that
// matches, and whether one does. words are what followed skein, flags
// included: ["projects", "add", "acme"] finds "projects add". A word in
// angle brackets matches one word that is not a flag. A caller asks only
// for words its own command tree did not take, so a 0.5 command whose words
// a row's pattern would match is never refused.
func Typed(words []string) (Name, bool) {
	var best Name
	found, longest := false, 0
	for _, r := range rows {
		if r.Kind != Command {
			continue
		}
		pat := strings.Fields(r.Old)
		if len(pat) > longest && matches(pat, words) {
			best, found, longest = r, true, len(pat)
		}
	}
	return best, found
}

// matches is whether words start with pat, a flag of pat found anywhere
// after its command and a word in angle brackets standing for any one word
// that is not a flag.
func matches(pat, words []string) bool {
	i := 0
	for _, p := range pat {
		if strings.HasPrefix(p, "-") {
			if !hasFlag(words[min(i, len(words)):], p) {
				return false
			}
			continue
		}
		if i >= len(words) {
			return false
		}
		w := words[i]
		if strings.HasPrefix(p, "<") {
			if strings.HasPrefix(w, "-") {
				return false
			}
		} else if w != p {
			return false
		}
		i++
	}
	return true
}

// hasFlag is whether words hold flag, alone or with its value after "=".
func hasFlag(words []string, flag string) bool {
	for _, w := range words {
		if w == flag || strings.HasPrefix(w, flag+"=") {
			return true
		}
	}
	return false
}

// Line is the one line a refusal or a warning prints for the row:
// "skein up: now skein fleet start". It names the replacement, or says
// that nothing replaces the name, and adds the row's note after a comma.
func (n Name) Line() string {
	old, now := n.Old, n.New
	if n.Kind == Command || n.Kind == Flag {
		old = "skein " + old
		if now != "" && !strings.HasPrefix(now, "-") {
			now = "skein " + now
		}
	}
	if n.Kind == Key {
		old = "skein.toml's " + old
	}
	line := old + ": "
	switch {
	case now != "":
		line += "now " + now
	case n.Note != "":
		line += "gone in 0.5"
	default:
		line += "gone in 0.5, with nothing in its place"
	}
	if n.Note != "" {
		line += ", " + n.Note
	}
	return line
}
