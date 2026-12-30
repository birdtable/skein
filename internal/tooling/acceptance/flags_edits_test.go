package acceptance

import (
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
)

// teamRoster is tidy with a team, shop, of a lead and a builder, and one
// builder outside it.
const teamRoster = `project  = "tidy"
skein    = "0.1"
launcher = "tmux"
cap      = 3

[teams.shop]
share = 1.0
lead  = "boss"

[agents]
boss = { kind = "lead", team = "shop", repo = "me/tidy" }
maker = { kind = "builder", team = "shop", reports_to = "boss", repo = "me/tidy" }
builder = { kind = "builder", repo = "me/tidy" }
`

// spikeSession is a session the fake claude lists, idle, in a config home
// inside the row's folder (runAdoptRows names it): pid 1, which never ends,
// working in a folder outside the project's home.
const spikeSession = `[{"sessionId":"aaaaaaaa-1111-4111-8111-111111111111","pid":1,"cwd":"/nonexistent/spike","name":"spike","kind":"interactive","status":"idle","startedAt":1}]`

// adoptFiles is tidy's roster and a config home that lists spike.
func adoptFiles() map[string]string {
	return map[string]string{"skein.toml": setupRoster, "claude/.claude.json": `{"oauthAccount": {"emailAddress": "ops@example.com"}}`, "claude/fake-agents.json": spikeSession}
}

// editsFlagRows are the flags and variables of the commands that edit the
// roster: add, team, adopt, remove and rename, each with its default and its
// effect, the dry run and the --apply form, held through the binary in a folder
// and a home of its own by the file each writes and its exit code (ruling 83,
// 11.6). adopt's --closed, which reads a transcript, is held by
// TestAdoptClosedResumesTheTranscriptByItsPath beside its refusal here.
var editsFlagRows = []flagRow{
	{name: "add says what it would add and writes nothing", args: []string{"agent", "add", "helper", "--kind", "builder", "--dry-run"}, flags: []string{"--kind"}, files: roster(),
		stdout: []string{`would add        helper to skein.toml  helper = { kind = "builder", repo = "me/tidy" }`, "would write      kinds/builder.toml"}},
	{name: "add --apply writes the line and the starter kind", args: []string{"agent", "add", "helper", "--kind", "builder", "--apply"}, flags: []string{"--kind", "--apply"}, files: roster(),
		stdout: []string{"added helper, a builder"}, wrote: []string{"skein.toml", "kinds/builder.toml"}},
	{name: "add --kind of no starter writes a blank kind", args: []string{"agent", "add", "helper", "--kind", "scout", "--apply"}, flags: []string{"--kind"}, files: roster(),
		stdout: []string{"kinds/scout.toml  from a blank template"}, wrote: []string{"skein.toml", "kinds/scout.toml"}},
	{name: "add without --kind is usage", args: []string{"agent", "add", "helper", "--file", "skein.toml", "--dry-run"}, flags: []string{"--file"}, files: roster(),
		code: ending.Code(ending.Usage), stderr: []string{`required flag(s) "kind" not set`}},
	{name: "add of a name the roster holds ends usage", args: []string{"agent", "add", "builder", "--kind", "builder", "--apply"}, flags: []string{"--kind"}, files: roster(),
		code: ending.Code(ending.Usage), stderr: []string{"builder is in the roster already"}},
	{name: "add --repo names the repo, not the first agent's", args: []string{"agent", "add", "helper", "--kind", "builder", "--repo", "me/other", "--apply"}, flags: []string{"--repo"}, files: roster(),
		stdout: []string{`repo = "me/other"`}, wrote: []string{"skein.toml", "kinds/builder.toml"}},
	{name: "add --team joins it, reporting to its lead", args: []string{"agent", "add", "helper", "--kind", "builder", "--team", "shop", "--apply"}, flags: []string{"--team"},
		files: map[string]string{"skein.toml": teamRoster}, stdout: []string{`team = "shop", reports_to = "boss"`}, wrote: []string{"skein.toml", "kinds/builder.toml"}},
	{name: "add --team of no team ends usage", args: []string{"agent", "add", "helper", "--kind", "builder", "--team", "nope", "--dry-run"}, flags: []string{"--team"}, files: roster(),
		code: ending.Code(ending.Usage), stderr: []string{"there is no [teams.nope] in skein.toml"}},
	{name: "add --reports-to names its parent", args: []string{"agent", "add", "helper", "--kind", "builder", "--reports-to", "builder", "--apply"}, flags: []string{"--reports-to"}, files: roster(),
		stdout: []string{`reports_to = "builder"`}, wrote: []string{"skein.toml", "kinds/builder.toml"}},
	{name: "add --reports-to of no agent ends usage", args: []string{"agent", "add", "helper", "--kind", "builder", "--reports-to", "ghost", "--dry-run"}, flags: []string{"--reports-to"}, files: roster(),
		code: ending.Code(ending.Usage), stderr: []string{"--reports-to ghost is not an agent in the roster"}},
	{name: "add --model --effort --context write the agent's own file", args: []string{"agent", "add", "helper", "--kind", "builder", "--model", "claude-opus-5-5", "--effort", "high", "--context", "200000", "--apply"},
		flags: []string{"--model", "--effort", "--context"}, files: roster(),
		stdout: []string{`agents/helper.toml  model = "claude-opus-5-5", effort = "high", context = 200000`}, wrote: []string{"skein.toml", "kinds/builder.toml", "agents/helper.toml"}},
	{name: "add --effort of no effort ends usage", args: []string{"agent", "add", "helper", "--kind", "builder", "--effort", "huge", "--apply"}, flags: []string{"--effort"}, files: roster(),
		code: ending.Code(ending.Usage), stderr: []string{`--effort: "huge" is not one of low, medium, high, xhigh, max`}},
	{name: "add --summary and --start go on its roster line", args: []string{"agent", "add", "helper", "--kind", "builder", "--summary", "keeps the docs", "--start", "on-demand", "--apply"},
		flags: []string{"--summary", "--start"}, files: roster(),
		stdout: []string{`start = "on-demand", summary = "keeps the docs"`}, wrote: []string{"skein.toml", "kinds/builder.toml"}},
	{name: "add --start of no start fails check, failed", args: []string{"agent", "add", "helper", "--kind", "builder", "--start", "never", "--apply"}, flags: []string{"--start"}, files: roster(),
		code: ending.Code(ending.Failed), stderr: []string{`start "never" is not one of auto, on-demand`}},

	{name: "team says what it would make, its lead lead and share 1", args: []string{"team", "update", "shop", "--file", "skein.toml", "--dry-run"}, flags: []string{"--file"}, files: roster(),
		stdout: []string{`would add        [teams.shop] to skein.toml  share = 1.0, lead = "lead"`, `builder = { kind = "builder", repo = "me/tidy", team = "shop", reports_to = "lead"`}},
	{name: "team --apply writes the team, its lead and the lead's kind", args: []string{"team", "update", "shop", "--apply"}, flags: []string{"--apply"}, files: roster(),
		wrote: []string{"skein.toml", "kinds/lead.toml"}},
	{name: "team --lead names the lead", args: []string{"team", "update", "shop", "--lead", "boss", "--dry-run"}, flags: []string{"--lead"}, files: roster(),
		stdout: []string{`share = 1.0, lead = "boss"`, `boss = { kind = "lead", team = "shop"`}},
	{name: "team --share sets its share", args: []string{"team", "update", "shop", "--share", "0.5", "--dry-run"}, flags: []string{"--share"}, files: roster(),
		stdout: []string{`share = 0.5, lead = "lead"`}},
	{name: "team --share above 1 ends usage", args: []string{"team", "update", "shop", "--share", "2", "--dry-run"}, flags: []string{"--share"}, files: roster(),
		code: ending.Code(ending.Usage), stderr: []string{"--share 2 is not above 0 and at most 1"}},
	{name: "team --cap sets the project's cap", args: []string{"team", "update", "shop", "--cap", "3", "--apply"}, flags: []string{"--cap", "--apply"}, files: roster(),
		stdout: []string{"cap in skein.toml  1 → 3"}, wrote: []string{"skein.toml", "kinds/lead.toml"}},

	{name: "remove says what it would remove and writes nothing", args: []string{"agent", "remove", "builder", "--file", "skein.toml", "--dry-run"}, flags: []string{"--file"}, files: roster(),
		stdout: []string{"would remove     builder from skein.toml"}},
	{name: "remove --yes takes its line out", args: []string{"agent", "remove", "builder", "--yes"}, flags: []string{"--yes"}, files: roster(),
		stdout: []string{"removed builder; 0 agents are left in the roster"}, wrote: []string{"skein.toml"}},
	{name: "remove of no agent ends usage", args: []string{"agent", "remove", "ghost", "--yes"}, flags: []string{"--yes"}, files: roster(),
		code: ending.Code(ending.Usage), stderr: []string{"ghost is not an agent in skein.toml"}},

	{name: "rename says what it would rename and writes nothing", args: []string{"agent", "rename", "builder", "maker", "--file", "skein.toml", "--dry-run"}, flags: []string{"--file"}, files: roster(),
		stdout: []string{`would rename     builder to maker in skein.toml  maker = { kind = "builder", repo = "me/tidy" }`}},
	{name: "rename --apply renames its line", args: []string{"agent", "rename", "builder", "maker", "--apply"}, flags: []string{"--apply"}, files: roster(),
		stdout: []string{"builder is now maker"}, wrote: []string{"skein.toml"}},
	{name: "rename of no agent ends usage", args: []string{"agent", "rename", "ghost", "maker", "--apply"}, flags: []string{"--apply"}, files: roster(),
		code: ending.Code(ending.Usage), stderr: []string{"ghost is not an agent in skein.toml"}},
	{name: "rename to no name ends usage", args: []string{"agent", "rename", "builder", "Bad_Name", "--apply"}, flags: []string{"--apply"}, files: roster(),
		code: ending.Code(ending.Usage), stderr: []string{"Bad_Name is not a name"}},
}

// updateFlagRows are agent update's rows, a slice of their own since every
// flag of it is owed a row, as the other editing commands' are not yet.
var updateFlagRows = []flagRow{ //nolint:gochecknoglobals // a fixed list the tests read
	{name: "agent update --lead says who it would report to and writes nothing", args: []string{"agent", "update", "builder", "--lead", "boss", "--dry-run"}, flags: []string{"--lead"},
		files: map[string]string{"skein.toml": teamRoster}, stdout: []string{"builder in skein.toml  reports to operator → boss", "nothing written"}},
	{name: "agent update --lead writes its reports_to", args: []string{"agent", "update", "builder", "--lead", "boss"}, flags: []string{"--lead"},
		files: map[string]string{"skein.toml": teamRoster}, stdout: []string{"builder reports to boss"}, wrote: []string{"skein.toml"}},
	{name: "agent update --lead operator has it report to nobody", args: []string{"agent", "update", "maker", "--lead", "operator"}, flags: []string{"--lead"},
		files: map[string]string{"skein.toml": teamRoster}, stdout: []string{"reports to boss → operator"}, wrote: []string{"skein.toml"}},
	{name: "agent update --lead of no agent ends usage", args: []string{"agent", "update", "builder", "--lead", "ghost"}, flags: []string{"--lead"}, files: roster(),
		code: ending.Code(ending.Usage), stdout: []string{"tidy has no agent called ghost to report to"}},
	{name: "agent update --lead of one under it ends usage", args: []string{"agent", "update", "boss", "--lead", "maker"}, flags: []string{"--lead"},
		files: map[string]string{"skein.toml": teamRoster}, code: ending.Code(ending.Usage), stdout: []string{"maker is under boss already, so each would report to the other"}},
	{name: "agent update without --lead is usage", args: []string{"agent", "update", "builder", "--file", "skein.toml"}, flags: []string{"--file"}, files: roster(),
		code: ending.Code(ending.Usage), stderr: []string{`required flag(s) "lead" not set`}},
}

// adoptFlagRows are adopt's rows, each run with claude's config home in its
// own folder, where adoptFiles lays out the session it lists.
var adoptFlagRows = []flagRow{
	{name: "adopt without --as is usage", args: []string{"agent", "import", "spike", "--file", "skein.toml", "--dry-run"}, flags: []string{"--file"}, files: adoptFiles(),
		code: ending.Code(ending.Usage), stderr: []string{`required flag(s) "as" not set`}},
	{name: "adopt --as of no name skein gives ends usage", args: []string{"agent", "import", "spike", "--as", "Bad_Name", "--dry-run"}, flags: []string{"--as"}, files: adoptFiles(),
		code: ending.Code(ending.Usage), stderr: []string{`"Bad_Name" is not a name skein can give a session`}},
	{name: "adopt of no session ends usage", args: []string{"agent", "import", "ghost", "--as", "spike", "--dry-run"}, flags: []string{"--as"}, files: adoptFiles(),
		code: ending.Code(ending.Usage), stderr: []string{"no session has the id or the name ghost"}},
	{name: "adopt of a session outside the home is refused without --dir", args: []string{"agent", "import", "spike", "--as", "spike", "--apply"}, flags: []string{"--as", "--apply"}, files: adoptFiles(),
		code: ending.Code(ending.Refused), stdout: []string{"the session works in /nonexistent/spike, outside the fleet's home"}},
	{name: "adopt --dir says what it would add and bind", args: []string{"agent", "import", "spike", "--as", "spike", "--dir", "--dry-run"}, flags: []string{"--dir"}, files: adoptFiles(),
		stdout: []string{`spike = { kind = "builder", repo = "me/tidy", dir = "/nonexistent/spike" }`, "would bind       spike to session aaaaaaaa-1111-4111-8111-111111111111"}},
	{name: "adopt --dir --apply writes its line and its kind", engine: true, args: []string{"agent", "import", "spike", "--as", "spike", "--dir", "--apply"}, flags: []string{"--dir", "--apply"}, files: adoptFiles(),
		stdout: []string{"imported session aaaaaaaa as spike, a builder"}, wrote: []string{"skein.toml", "kinds/builder.toml"}},
	{name: "adopt --kind --repo --reports-to go on its line", engine: true, args: []string{"agent", "import", "spike", "--as", "spike", "--dir", "--kind", "lead", "--repo", "me/other", "--reports-to", "builder", "--apply"},
		flags: []string{"--kind", "--repo", "--reports-to"}, files: adoptFiles(),
		stdout: []string{`spike = { kind = "lead", reports_to = "builder", repo = "me/other", dir = "/nonexistent/spike" }`}, wrote: []string{"skein.toml", "kinds/lead.toml"}},
	{name: "adopt --team of no team ends usage", args: []string{"agent", "import", "spike", "--as", "spike", "--team", "nope", "--dry-run"}, flags: []string{"--team"}, files: adoptFiles(),
		code: ending.Code(ending.Usage), stderr: []string{"there is no [teams.nope] in skein.toml"}},
	{name: "adopt --reports-to of no agent ends usage", args: []string{"agent", "import", "spike", "--as", "spike", "--reports-to", "ghost", "--dry-run"}, flags: []string{"--reports-to"}, files: adoptFiles(),
		code: ending.Code(ending.Usage), stderr: []string{"--reports-to ghost is not an agent in the roster"}},
	{name: "adopt --closed of no full id ends usage", args: []string{"agent", "import", "spike", "--as", "spike", "--closed", "--dry-run"}, flags: []string{"--closed"}, files: adoptFiles(),
		code: ending.Code(ending.Usage), stderr: []string{`--closed takes a session's full id`}},
}

// runAdoptRows runs rows as runFlagRows does, each with CLAUDE_CONFIG_DIR the
// claude folder under its own: a home two rows share is refused (#823), so
// the folder is the row's, known only once it runs.
func runAdoptRows(t *testing.T, rows []flagRow) {
	t.Helper()
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			t.Parallel()
			if p := r.problems(); len(p) > 0 {
				t.Fatalf("row %q: %s", r.name, strings.Join(p, "; "))
			}
			dir := t.TempDir()
			env := maps.Clone(r.env)
			if env == nil {
				env = map[string]string{}
			}
			env["CLAUDE_CONFIG_DIR"] = filepath.Join(dir, "claude")
			r.env = env
			if d := r.run(t, dir); len(d) > 0 {
				t.Errorf("row %q: %s", r.name, strings.Join(d, "\n"))
			}
		})
	}
}

// editsEnvRows are SKEIN_FILE and SKEIN_FLEET on each editing command:
// SKEIN_FILE names the roster when the folder holds none, and a SKEIN_FLEET
// the registry does not hold, with no roster to fall back on, ends not ready. Each is a
// dry run, so neither writes. The folder holds other.toml alone, and the plan
// names it.
func editsEnvRows() []flagRow {
	editors := []struct {
		name string
		args []string
		flag string
		word string
	}{
		{"agent add", []string{"agent", "add", "helper", "--kind", "builder", "--dry-run"}, "--kind", "would add        helper to other.toml"},
		{"team update", []string{"team", "update", "shop", "--share", "0.5", "--dry-run"}, "--share", "would add        [teams.shop] to other.toml"},
		{"agent remove", []string{"agent", "remove", "builder", "--file", "other.toml", "--dry-run"}, "--file", "would remove     builder from other.toml"},
		{"agent rename", []string{"agent", "rename", "builder", "maker", "--file", "other.toml", "--dry-run"}, "--file", "would rename     builder to maker in other.toml"},
	}
	var rows []flagRow
	for _, c := range editors {
		rows = append(rows,
			flagRow{name: c.name + " SKEIN_FILE names the roster", args: c.args, flags: []string{c.flag},
				files: map[string]string{"other.toml": setupRoster}, env: map[string]string{"SKEIN_FILE": "other.toml"}, stdout: []string{c.word}},
			flagRow{name: c.name + " SKEIN_FLEET of no project, and no roster, is not ready", args: c.args, flags: []string{c.flag},
				env: map[string]string{"SKEIN_FLEET": "ghost"}, code: ending.Code(ending.NotReady), stderr: []string{"SKEIN_FLEET=ghost is not a registered fleet"}})
	}
	rows = append(rows,
		flagRow{name: "adopt SKEIN_FLEET of no project, and no roster, is not ready", args: []string{"agent", "import", "spike", "--as", "spike", "--dry-run"}, flags: []string{"--as"},
			env: map[string]string{"SKEIN_FLEET": "ghost"}, code: ending.Code(ending.NotReady), stderr: []string{"SKEIN_FLEET=ghost is not a registered fleet"}})
	return rows
}

// The roster-editing commands' flags and variables hold through the binary, in
// parallel (ruling 83).
//
// What it costs when this fails: a command thinned later writes another line,
// another file or nothing, under a flag whose help still says what it did.
func TestTheEditingCommandsFlagsHoldAsRowsSay(t *testing.T) {
	t.Parallel()
	runFlagRows(t, slices.Concat(editsFlagRows, updateFlagRows, editsEnvRows()))
	runAdoptRows(t, adoptFlagRows)
}
