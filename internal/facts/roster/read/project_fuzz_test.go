package read

import (
	"os"
	"path"
	"path/filepath"
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// Whatever skein.toml, a kind's file and an agent's file hold, ProjectFiles
// returns their Docs or an error, and never panics; with no error it read
// each of the three, in order, and the .md beside them. The seeds are
// every seed formation's FuzzParse and config's FuzzLoad carry, so a crash
// that ever mattered to either is held here too.
//
// What it costs when this fails: check panics on a typo, or a start reads
// a roster with a file left out of it and says nothing.
func FuzzReadProject(f *testing.F) {
	const opus = "model = \"opus\"\n"
	rosters, _ := filepath.Glob("../../../app/rostertree/testdata/*.toml")
	rosters = append(rosters, filepath.Join(acme, "skein.toml"))
	for _, p := range rosters {
		f.Add(seed(f, p), []byte(nil), []byte(nil))
	}
	for _, p := range []string{"kinds/builder.toml", "kinds/reviewer.toml", "agents/web-builder.toml"} {
		f.Add([]byte(nil), seed(f, filepath.Join("../../../tooling/fixtures/acme", p)), []byte(opus))
	}
	f.Add([]byte("project = \"acme\"\nskein = \"0.1\"\nlauncher = \"ssh\"\ncap = 2\n[launcher]\nhost = \"box\"\n"), []byte(nil), []byte(nil))
	f.Add([]byte("project = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 2\n"+
		"[[agent]]\nname = \"a\"\nreports_to = \"b\"\n[[agent]]\nname = \"b\"\nreports_to = \"a\"\n"), []byte(nil), []byte(nil))
	f.Add([]byte("[[agent]]\nname = \"\"\n[teams.x]\nshare = -1\n"), []byte(nil), []byte(nil))
	f.Add([]byte("cap = 1e999\n"), []byte(nil), []byte(nil))
	f.Add([]byte(nil), []byte("context = 2e9\nmcp = [1]\n"), []byte("max = 1\n"))
	f.Add([]byte(nil), []byte("context_max = 100_000\ncontext = 1_000_000\n"), []byte("mcp_deny = [\"a\"]\nmcp = [\"a\"]\n"))
	f.Add([]byte("[launcher]\n"), []byte("[t]\n"), []byte("u = {}\n"))
	f.Fuzz(func(t *testing.T, roster, kind, agent []byte) {
		dir := isolate.TempDir(t)
		for name, body := range map[string][]byte{"kinds/builder.toml": kind, "agents/builder-2.toml": agent, "kinds/orchestrator.md": []byte("x")} {
			p := filepath.Join(dir, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, body, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		file := filepath.Join(dir, "skein.toml")
		files, finds, err := ProjectFiles(Paths{Roster: file, Source: append([]byte{}, roster...)})
		if len(finds) != 0 {
			t.Fatalf("findings on well-named files: %v", finds)
		}
		if cs := Companions(files); len(cs) != 1 || cs[0].Path != path.Join("kinds", "orchestrator.md") || cs[0].Bytes != 1 {
			t.Fatalf("companions %+v, want kinds/orchestrator.md of 1 byte", cs)
		}
		if err != nil {
			return
		}
		var levels []string
		for _, d := range files.Docs {
			levels = append(levels, d.Level)
		}
		if len(levels) != 3 || levels[0] != Project || levels[1] != Kind || levels[2] != Agent || files.Docs[0].Path != file {
			t.Fatalf("docs %v (first %s), want project, kind, agent with the roster's path first", levels, files.Docs[0].Path)
		}
	})
}

// seed is a seed file's bytes.
func seed(f *testing.F, file string) []byte {
	f.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		f.Fatal(err)
	}
	return b
}
