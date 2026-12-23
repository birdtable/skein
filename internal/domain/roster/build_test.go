package roster

import (
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/tomllines"
)

// files is a Beside of files held in memory, by their path with slashes.
type files map[string]string

func (f files) File(path string) spec.Doc {
	path = strings.ReplaceAll(path, `\`, "/")
	d, err := tomllines.Doc(path, "", []byte(f[path]))
	if err != nil {
		return spec.Doc{Path: path}
	}
	return d
}

func (f files) List(dir string) []string {
	var out []string
	for p := range f {
		if name, ok := strings.CutPrefix(p, strings.ReplaceAll(dir, `\`, "/")+"/"); ok {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

func build(t *testing.T, src string, beside files) (*Formation, error) {
	t.Helper()
	doc, err := tomllines.Doc("skein.toml", "project", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	return Build(doc, []byte(src), beside)
}

const buildHead = "fleet = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 2\n"

// The roster is the Doc's: the agents in the file's order, an [[agent]]
// block's before the [agents] lines', and a kind's and an agent's settings
// from the files beside it.
//
// What it costs when this fails: the lead is no longer the first agent up,
// or a kind's model and an agent's own are left out of every plan.
func TestBuildMakesTheRosterOfADoc(t *testing.T) {
	t.Parallel()
	src := buildHead + "[[agent]]\nname = \"zed\"\nrole = \"b\"\nrepo = \"a/b\"\nworktree = \"v\"\n[[agent]]\nname = \"amy\"\nrole = \"b\"\nrepo = \"a/b\"\nworktree = \"w\"\n" +
		"[agents]\nyan = { kind = \"b\", repo = \"a/b\" }\nbob = { kind = \"b\", repo = \"a/b\", reports_to = \"zed\" }\n"
	f, err := build(t, src, files{"kinds/b.toml": "model = \"opus\"\nmax = 3\nworktree = true\n", "agents/bob.toml": "effort = \"high\"\ncontext = 9\n"})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, a := range f.Agents {
		got = append(got, a.Name)
	}
	if want := []string{"zed", "amy", "yan", "bob"}; !slices.Equal(got, want) {
		t.Errorf("agents %v, want %v", got, want)
	}
	if len(f.Kinds) != 1 || f.Kinds[0].Model != "opus" || f.Kinds[0].Max != 3 || !f.Kinds[0].Worktree {
		t.Errorf("the kind's file: %+v", f.Kinds)
	}
	if bob := f.Agents[3]; bob.Effort != "high" || bob.Context != 9 || bob.ReportsTo != "zed" {
		t.Errorf("the agent's file: %+v", bob)
	}
	if string(f.Source()) != src {
		t.Error("Source is not the file's bytes")
	}
}

// Each key skein does not know is told once, by the header or the key that
// writes it, in the file's order: a warning, or a refusal in the security
// class.
//
// What it costs when this fails: a misspelt deny is read past in silence, or
// check names a line that does not hold the key.
func TestBuildTellsEachUnknownKeyByItsLine(t *testing.T) {
	t.Parallel()
	for src, want := range map[string][]string{
		"capp = 3\n":                                              {"5: capp is not a key skein knows (expected a top-level key). Did you mean cap?"},
		"[teamz.core]\nshare = 1\n":                               {"5: teamz.core is not a key skein knows (expected a top-level key). Did you mean teams?"},
		"[x]\na = 1\n[x.y]\nb = 1\n":                              {"5: x is not a key skein knows (expected a top-level key)", "7: x.y is not a key skein knows (expected a top-level key)"},
		"[[widget]]\na = 1\n[[widget]]\nb = 1\n":                  {"5: widget is not a key skein knows (expected a top-level key)", "7: widget is not a key skein knows (expected a top-level key)"},
		"x = { y = 1 }\n":                                         {"5: x is not a key skein knows (expected a top-level key)"},
		"[teams.a]\nzz = 1\n[qq]\n[teams.b]\nyy = 1\n":            {"6: teams.a.zz is not a key skein knows (expected a key of [teams.a])", "7: qq is not a key skein knows (expected a top-level key)", "9: teams.b.yy is not a key skein knows (expected a key of [teams.b])"},
		"[[agent]]\nname = \"a\"\nidel_timeout = \"30m\"\n":       {"7: agent.idel_timeout is not a key skein knows (expected a key of [[agent]]). Did you mean idle_timeout?"},
		"[repos.\"a.b/c\"]\nfoo = 1\n[agents]\n\"é\" = {q = 1}\n": {"6: repos.a.b/c.foo is not a key skein knows (expected a key of [repos.a.b/c])", "8: agents.é.q is not a key skein knows (expected a key of [agents.é])"},
	} {
		doc, err := tomllines.Doc("skein.toml", "project", []byte(buildHead+src))
		if err != nil {
			t.Fatal(err)
		}
		f := &Formation{path: "skein.toml", doc: doc}
		found, err := spec.Bind(&doc, f)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.tell(found); err != nil {
			t.Errorf("%q: refused: %v", src, err)
		}
		var got []string
		for _, u := range f.Unknown() {
			got = append(got, strings.TrimPrefix(f.errAt(u.Line, "%s", u.Msg).Error(), "skein.toml:"))
		}
		if !slices.Equal(got, want) {
			t.Errorf("%q:\n got %q\nwant %q", src, got, want)
		}
	}
	if _, err := build(t, buildHead+"[agents]\nhub = { kind = \"b\", repo = \"a/b\", scop = [\"x\"] }\n", nil); err == nil || err.Error() != "skein.toml:6: agents.hub.scop is not a key skein knows (expected a key of [agents.hub])" {
		t.Errorf("the security class: %v", err)
	}
}

// Every value of the wrong kind is told, each with its line, its key and the
// kind the key takes, in words a person who wrote the file reads.
func TestBuildTellsEveryWrongKind(t *testing.T) {
	t.Parallel()
	_, err := build(t, "fleet = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = \"two\"\n[[agent]]\nname = \"a\"\ncontext = 1.5\n[lanes]\nx = [\"a\", 2]\n", nil)
	want := "skein.toml:4: cap is a string here, an integer was expected\nskein.toml:7: agent.context is a float here, an integer was expected\nskein.toml:9: lanes.x is an integer here, a string was expected"
	if err == nil || err.Error() != want {
		t.Errorf("got:\n%v\nwant:\n%s", err, want)
	}
	if _, err := build(t, "[launcher]\nhost = \"box\"\n", nil); err == nil || !strings.Contains(err.Error(), "skein.toml:1: [launcher] is a table of machine.toml's") {
		t.Errorf("the machine's launcher: %v", err)
	}
}
