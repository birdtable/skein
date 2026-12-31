package rostertree

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	domainroster "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// keptRepo is a roster repo and a machine folder written under a fresh
// folder, every file an hour old, and the Paths that load them.
func keptRepo(t *testing.T, files map[string]string) (Paths, string) {
	t.Helper()
	root := isolate.TempDir(t)
	repo, mach := filepath.Join(root, "roster"), filepath.Join(root, "xdg", "skein")
	for name, body := range files {
		dir := repo
		if name == "machine.toml" || name == MachineMD {
			dir = mach
		}
		write(t, filepath.Join(dir, name), body)
	}
	agedBy(t, time.Hour, root)
	return Paths{Roster: filepath.Join(repo, "skein.toml"), Machine: filepath.Join(mach, "machine.toml")}, root
}

func write(t *testing.T, p, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// agedBy sets every file and folder under root back by d.
func agedBy(t *testing.T, d time.Duration, root string) {
	t.Helper()
	then := time.Now().Add(-d)
	err := filepath.WalkDir(root, func(p string, _ fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		return os.Chtimes(p, then, then)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func keptLoad(t *testing.T, k *keeper, p Paths) *domainroster.Tree {
	t.Helper()
	tr, err := k.load(p)
	if err != nil {
		t.Fatal(err)
	}
	return tr
}

// A kept tree is the one read before while nothing it came from has
// changed, and read again once a file it read changes, a file appears or
// goes in a folder it listed or looked in, or machine.toml changes; a file
// changed in the last moments, or a roster handed in, is read every time.
//
// What it costs when this fails: the Engine's worker serves a command on a
// roster a person has since edited (an agent added, a kind's setting moved),
// or reads every file of the roster again for each command it serves, which
// is the CPU the worker spent in GC.
func TestAKeptTreeIsReadAgainOnlyWhenAFileItCameFromChanges(t *testing.T) {
	t.Parallel()
	p, root := keptRepo(t, map[string]string{
		"skein.toml":            roster,
		"kinds/builder.toml":    "model = \"sonnet\"\n",
		"kinds/orchestrator.md": "# Orchestrator\n",
		"machine.toml":          "",
	})
	repo := filepath.Dir(p.Roster)
	var k keeper
	first := keptLoad(t, &k, p)
	if keptLoad(t, &k, p) != first {
		t.Fatal("an unchanged roster was read again")
	}

	steps := []struct {
		what   string
		change func()
		check  func(*domainroster.Tree) string
	}{
		{"a kind's file edited", func() { write(t, filepath.Join(repo, "kinds", "builder.toml"), "model = \"opus\"\n") }, func(tr *domainroster.Tree) string {
			if m := resolve(t, tr, "builder-2").Model; m != "opus" {
				return "builder-2's model reads " + m
			}
			return ""
		}},
		{"an agent's file added", func() { write(t, filepath.Join(repo, "agents", "builder-3.toml"), "effort = \"high\"\n") }, func(tr *domainroster.Tree) string {
			if e := resolve(t, tr, "builder-3").Effort; e != "high" {
				return "builder-3's effort reads " + e
			}
			return ""
		}},
		{"an agent's file taken away", func() { must(t, os.Remove(filepath.Join(repo, "agents", "builder-3.toml"))) }, func(tr *domainroster.Tree) string {
			if e := resolve(t, tr, "builder-3").Effort; e == "high" {
				return "builder-3's effort still reads high"
			}
			return ""
		}},
		{"machine.toml edited", func() { write(t, p.Machine, "[defaults]\ndeny = [\"WebFetch\"]\n") }, func(tr *domainroster.Tree) string {
			if d := resolve(t, tr, "hub").Deny; !slices.Contains(d, "WebFetch") {
				return fmt.Sprintf("hub's denies read %v", d)
			}
			return ""
		}},
		{"the roster edited", func() {
			write(t, p.Roster, roster+"builder-4 = { kind = \"builder\", reports_to = \"hub\", repo = \"acme/shop\" }\n")
		}, func(tr *domainroster.Tree) string {
			if _, ok := tr.Formation.Agent("builder-4"); !ok {
				return "builder-4 is not in the roster read"
			}
			return ""
		}},
	}
	was := first
	for i, s := range steps {
		s.change()
		// each step an older time than the one before it never had, so
		// only what the step wrote reads as changed
		agedBy(t, time.Hour-time.Duration(i+1)*time.Minute, root)
		got := keptLoad(t, &k, p)
		if got == was {
			t.Fatalf("%s: the tree read before was handed back", s.what)
		}
		if why := s.check(got); why != "" {
			t.Fatalf("%s: %s", s.what, why)
		}
		if keptLoad(t, &k, p) != got {
			t.Fatalf("%s: the tree was read again with nothing changed after", s.what)
		}
		was = got
	}

	write(t, filepath.Join(repo, "kinds", "builder.toml"), "model = \"sonnet\"\n")
	settling := keptLoad(t, &k, p)
	if settling == was || keptLoad(t, &k, p) == settling {
		t.Fatal("a tree read from a file changed a moment ago was kept")
	}

	src := Paths{Roster: p.Roster, Machine: p.Machine, Source: []byte(roster)}
	handed := keptLoad(t, &k, src)
	if keptLoad(t, &k, src) == handed {
		t.Fatal("a roster handed in was kept")
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// Load hands each caller a tree of its own, which it may change, however
// long its files have stood; LoadKept hands back the one shared tree.
//
// What it costs when this fails: a change one caller makes to its tree, a
// test's roster gate or a command's own, is read by the next caller of the
// same roster, which runs on settings no file holds.
func TestLoadHandsEachCallerATreeOfItsOwn(t *testing.T) {
	t.Parallel()
	p, _ := keptRepo(t, map[string]string{"skein.toml": roster, "kinds/builder.toml": "", "kinds/orchestrator.md": "# Orchestrator\n", "machine.toml": ""})
	first, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	first.Formation.Cap = 99
	second, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if second == first || second.Formation.Cap == 99 {
		t.Errorf("a second Load read the first caller's change: cap %d", second.Formation.Cap)
	}
	kept, err := LoadKept(p)
	if err != nil {
		t.Fatal(err)
	}
	again, err := LoadKept(p)
	if err != nil {
		t.Fatal(err)
	}
	if again != kept {
		t.Error("LoadKept read an unchanged roster again")
	}
}

// removing is the wired reader, which removes path once it has read it.
type removing struct {
	spec.ConfigFiles
	path string
}

func (r removing) Read(path string, limit int64) ([]byte, error) {
	b, err := r.ConfigFiles.Read(path, limit)
	if path == r.path && err == nil {
		err = os.Remove(path)
	}
	return b, err
}

func (r removing) ForOneLoad() spec.ConfigFiles {
	return removing{r.ConfigFiles.ForOneLoad(), r.path}
}

// A card removed while the tree is read, from a folder the tree never lists,
// is not kept with the tree: the machine's, known before the read, and one
// the roster names, known only once the roster is read.
//
// What it costs when this fails: a card a person removed is briefed to agents
// for as long as it stays away.
func TestATreeWhoseFileWentAsItWasReadIsReadAgain(t *testing.T) { //nolint:paralleltest // serial: it swaps the wired config reader
	carded := "fleet = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 2\n\n[[agent]]\nname = \"hub\"\nrole = \"hub\"\nrepo = \"acme/hq\"\nworktree = \"hub\"\ncard = \"docs/hub.md\"\n"
	for _, name := range []string{MachineMD, "docs/hub.md"} {
		p, _ := keptRepo(t, map[string]string{"skein.toml": carded, "machine.toml": "", MachineMD: "# Box\n", "docs/hub.md": "# Hub\n", "kinds/builder.toml": "", "kinds/orchestrator.md": "# Orchestrator\n"})
		dir := filepath.Dir(p.Roster)
		if name == MachineMD {
			dir = filepath.Dir(p.Machine)
		}
		files, err := spec.WiredConfigFiles()
		must(t, err)
		restore := spec.RegisterConfigFiles(removing{files, filepath.Join(dir, name)})
		t.Cleanup(restore)
		var k keeper
		first := keptLoad(t, &k, p)
		restore()
		if keptLoad(t, &k, p) == first {
			t.Errorf("the tree read as %s went was kept", name)
		}
	}
}
