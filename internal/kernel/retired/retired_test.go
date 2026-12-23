package retired

import (
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/names"
)

// v04 is every command name internal/kernel/names held at v0.4.12, frozen.
var v04 = []string{ //nolint:gochecknoglobals // the frozen names, read by one test
	"add", "adopt", "assign", "backup", "check", "config", "doctor", "down", "engine",
	"export", "forge", "hook", "init", "job", "log", "open", "park", "plan", "projects",
	"proven", "prune", "ps", "release", "remove", "rename", "report", "engine restart", "restore",
	"run", "send", "setup", "start", "status", "stop", "team", "tui", "up", "usage",
	"verify", "version", "warm",
}

// A name that leaves internal/kernel/names leaves with its row here: each
// of v0.4.12's command names the package no longer holds is a word of a
// command row.
//
// What it costs when this fails: a renamed command's old name answers
// "unknown command", with no line naming the new one, and the help's
// "Renamed in 0.6" block and fleet check leave it out.
func TestEveryNameNamesLeftIsHere(t *testing.T) {
	t.Parallel()
	now := map[string]bool{}
	for _, k := range names.Keys() {
		now[names.Expand("{"+k+"}")] = true
	}
	if len(now) == 0 {
		t.Fatal("names holds no command, so this checked nothing")
	}
	inTable := map[string]bool{}
	for _, r := range rows {
		if r.Kind != Command {
			continue
		}
		for w := range strings.FieldsSeq(r.Old) {
			if !strings.HasPrefix(w, "-") && !strings.HasPrefix(w, "<") {
				inTable[w] = true
			}
		}
	}
	for _, old := range v04 {
		if !now[old] && !inTable[old] {
			t.Errorf("skein %s is no longer a command and has no row in the retired table", old)
		}
	}
}

// The table holds every name the 0.6 rename retires, so the refusals, the
// help and fleet check each cover all of them.
//
// What it costs when this fails: a name the operator approved retiring is
// not refused, and a script or a skill typing it acts under the old name.
func TestEveryNameTheIssueRetiresIsHere(t *testing.T) {
	t.Parallel()
	want := map[Kind][]string{
		Command: {
			"up", "down", "plan", "park", "open", "status", "ps", "release", "adopt", "setup",
			"projects", "projects add", "projects forget", "tui", "view", "verify", "backup", "restore", "export", "config", "lead <name> --team",
			"team <team>", "start <name>", "stop <name>", "send", "run", "add", "remove",
			"rename", "config --diff", "hook floor", "check", "report", "usage", "ledger",
			"status --others",
		},
		Flag: {
			"--project", "--apply", "up --watch", "init --project", "export --name",
			"restore --machine", "engine stop --park-first",
			"start --all", "stop --all",
		},
		Env: {"SKEIN_PROJECT"},
		Key: {"project"},
	}
	for kind, olds := range want {
		for _, old := range olds {
			if _, ok := Find(kind, old); !ok {
				t.Errorf("no %s row retires %q", kind, old)
			}
		}
	}
}

// Every row is whole and its own: one row a name, each saying what
// replaces it or why nothing does, and no new name retired again.
//
// What it costs when this fails: two rows give one old name two lines, or a
// refusal sends a person to a name that is itself refused.
func TestEveryRowIsWholeAndItsOwn(t *testing.T) {
	t.Parallel()
	if len(rows) < 50 {
		t.Fatalf("%d rows", len(rows))
	}
	seen := map[Name]bool{}
	for _, r := range rows {
		k := Name{Kind: r.Kind, Old: r.Old}
		if seen[k] {
			t.Errorf("%s %q has two rows", r.Kind, r.Old)
		}
		seen[k] = true
		if r.Old == "" || r.Old != strings.TrimSpace(r.Old) {
			t.Errorf("%s row with old name %q", r.Kind, r.Old)
		}
		if r.New == "" && r.Note == "" {
			t.Errorf("%s %q names no replacement and says no why", r.Kind, r.Old)
		}
		if r.New == r.Old {
			t.Errorf("%s %q is replaced by itself", r.Kind, r.Old)
		}
		if strings.ContainsAny(r.Note, ";—") {
			t.Errorf("%s %q: its note %q holds a semicolon or an em dash", r.Kind, r.Old, r.Note)
		}
		switch r.Kind {
		case Command:
			if w := strings.Fields(r.Old)[0]; w != strings.ToLower(w) || strings.HasPrefix(w, "-") {
				t.Errorf("command row %q does not start with a command", r.Old)
			}
		case Flag:
			if !strings.Contains(r.Old, "--") {
				t.Errorf("flag row %q names no flag", r.Old)
			}
		case Env:
			if r.Old != strings.ToUpper(r.Old) || r.New != strings.ToUpper(r.New) {
				t.Errorf("environment row %q → %q is not upper case", r.Old, r.New)
			}
		case Key:
		default:
			t.Errorf("%q has kind %q", r.Old, r.Kind)
		}
	}
	for _, r := range rows {
		if r.New == "" {
			continue
		}
		if again, ok := Find(r.Kind, r.New); ok {
			t.Errorf("%q is replaced by %q, which is retired too (%q)", r.Old, r.New, again.Line())
		}
	}
	if got := All(); !slices.Equal(got, rows) || &got[0] == &rows[0] {
		t.Error("All is not a copy of the table")
	}
}

// Line is the one line each refusal prints, said the same way for every
// kind of name.
//
// What it costs when this fails: a refusal or a warning names the new form
// wrongly, and a person types a command that does not exist.
func TestLineNamesTheReplacement(t *testing.T) {
	t.Parallel()
	cases := []struct {
		kind Kind
		old  string
		want string
	}{
		{Command, "up", "skein up: now skein fleet start"},
		{Command, "down", "skein down: now skein fleet stop, which stands every agent down too"},
		{Command, "projects add", "skein projects add: now skein fleet init"},
		{Command, "status", "skein status: now skein agent, or skein fleet show for the overview"},
		{Command, "tui", "skein tui: gone in 0.6, skein alone opens the app"},
		{Flag, "--project", "skein --project: now --fleet"},
		{Flag, "up --watch", "skein up --watch: now skein fleet start, which starts what waits or falls from then on"},
		{Flag, "export --name", "skein export --name: gone in 0.6, an export names its own folder, and skein data export --to says where that goes"},
		{Flag, "init --project", "skein init --project: now skein fleet init --name"},
		{Flag, "--apply", "skein --apply: refused from v0.7, a command acts, and -n previews"},
		{Env, "SKEIN_PROJECT", "SKEIN_PROJECT: now SKEIN_FLEET"},
		{Key, "project", "skein.toml's project: now fleet, refused from v0.7"},
	}
	for _, c := range cases {
		r, ok := Find(c.kind, c.old)
		if !ok {
			t.Errorf("no %s row for %q", c.kind, c.old)
			continue
		}
		if got := r.Line(); got != c.want {
			t.Errorf("%s %q: %q, want %q", c.kind, c.old, got, c.want)
		}
	}
	if got := (Name{Kind: Command, Old: "x"}).Line(); got != "skein x: gone in 0.6, with nothing in its place" {
		t.Errorf("a row with neither a new name nor a note: %q", got)
	}
	if _, ok := Find(Flag, "up"); ok {
		t.Error("Find took a command row for a flag")
	}
}

// Typed finds the longest command row the typed words start with, a word in
// angle brackets standing for one word that is not a flag.
//
// What it costs when this fails: `skein projects add` is told to use
// `fleet list`, or `skein stop --all` is read as stopping an agent called
// --all.
func TestTypedFindsTheLongestRow(t *testing.T) {
	t.Parallel()
	cases := []struct {
		words []string
		want  string // the row's Old, "" for none
	}{
		{[]string{"up", "--apply"}, "up"},
		{[]string{"projects"}, "projects"},
		{[]string{"projects", "add", "/tmp/acme/skein.toml"}, "projects add"},
		{[]string{"projects", "forget", "acme"}, "projects forget"},
		{[]string{"status", "--json"}, "status"},
		{[]string{"status", "--others"}, "status --others"},
		{[]string{"status", "--others=true"}, "status --others"},
		{[]string{"start", "builder-2"}, "start <name>"},
		{[]string{"stop", "--all"}, "stop"},
		{[]string{"lead", "hub", "--team", "core"}, "lead <name> --team"},
		{[]string{"lead", "hub"}, ""},
		{[]string{"log", "now", "text"}, ""},
		{[]string{"log"}, ""},
		{[]string{"config", "diff", "hub"}, "config diff"},
		{[]string{"doctor"}, ""},
		{nil, ""},
	}
	for _, c := range cases {
		r, ok := Typed(c.words)
		if ok != (c.want != "") || r.Old != c.want {
			t.Errorf("Typed(%q) = %q, %v, want %q", c.words, r.Old, ok, c.want)
		}
	}
}
