package rostertree

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	domainroster "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// reads is the config files' reader the tests wire: the machine's own, with
// each Read and Machine counted by its path, so a test counts the reads of
// the files in its own folder while the others run beside it.
type reads struct {
	spec.ConfigFiles
	mu sync.Mutex
	by map[string]int
}

//nolint:gochecknoglobals // the one reader the tests' process wires, guarded inside
var counted *reads

// countReads wires reads over the reader machine.Wire wired.
func countReads() {
	wired, err := spec.WiredConfigFiles()
	if err != nil {
		panic(err) // TestMain wired it the line before
	}
	counted = &reads{ConfigFiles: wired, by: map[string]int{}}
	spec.RegisterConfigFiles(counted)
}

func (r *reads) count(path string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.by[path]++
}

func (r *reads) Read(path string, limit int64) ([]byte, error) {
	r.count(path)
	return r.ConfigFiles.Read(path, limit)
}

// ForOneLoad counts the reads of one load as Read does.
func (r *reads) ForOneLoad() spec.ConfigFiles {
	return loadReads{ConfigFiles: r.ConfigFiles.ForOneLoad(), of: r}
}

// loadReads is one load's reader, each Read counted by of.
type loadReads struct {
	spec.ConfigFiles
	of *reads
}

func (l loadReads) Read(path string, limit int64) ([]byte, error) {
	l.of.count(path)
	return l.ConfigFiles.Read(path, limit)
}

// under is how many reads were made of files under root, by the path's
// part below it.
func (r *reads) under(root string) map[string]int {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := map[string]int{}
	for p, n := range r.by {
		if rel, err := filepath.Rel(root, p); err == nil && !strings.HasPrefix(rel, "..") {
			out[rel] = n
		}
	}
	return out
}

func sum(m map[string]int) int {
	n := 0
	for _, v := range m {
		n += v
	}
	return n
}

// A round, and a command served after it, read the roster's files once
// while none of them changes: LoadKept hands back the kept tree, and its
// Resolve reads no instruction file again for any agent. An instruction
// file edited is read again at the next load, and its digest moves.
//
// What it costs when this fails: every round and every served command reads
// every config file and walks each one's folders for trust, for every
// agent: the GC-bound CPU the 14 Dec watch caught.
func TestARoundReadsTheConfigOnceWhileNoFileChanges(t *testing.T) {
	t.Parallel()
	p, root := keptRepo(t, map[string]string{
		"skein.toml":            roster,
		"skein.md":              "# acme\n",
		"kinds/builder.toml":    "model = \"sonnet\"\n",
		"kinds/builder.md":      "# Builder\n",
		"kinds/orchestrator.md": "# Orchestrator\n",
		"agents/hub.md":         "# Hub\n",
		"machine.toml":          "",
		"machine.md":            "# box\n",
	})
	var k keeper
	round := func() map[string]string {
		t.Helper()
		tr := keptLoad(t, &k, p)
		out := map[string]string{}
		for _, a := range tr.Agents() {
			e := resolve(t, tr, a)
			out[a] = e.Hash
		}
		return out
	}
	first := round()
	once := counted.under(root)
	for path, n := range once {
		if n > 2 { // machine.toml is read as the machine's file and as a layer
			t.Errorf("the first round read %s %d times", path, n)
		}
	}
	for _, md := range []string{"roster/skein.md", "roster/kinds/builder.md", "roster/kinds/orchestrator.md", "roster/agents/hub.md", "xdg/skein/machine.md"} {
		if n := once[filepath.FromSlash(md)]; n != 1 {
			t.Errorf("the first round read %s %d times, want once for every agent", md, n)
		}
	}
	for range 3 {
		round()
	}
	if again := counted.under(root); sum(again) != sum(once) {
		t.Errorf("three more rounds with nothing changed read %d files more: %v", sum(again)-sum(once), again)
	}

	hub := filepath.Join(filepath.Dir(p.Roster), "agents", "hub.md")
	write(t, hub, "# Hub, longer\n")
	then := time.Now().Add(-time.Hour + time.Minute)
	must(t, os.Chtimes(hub, then, then))
	moved := round()
	if counted.under(root)[filepath.Join("roster", "agents", "hub.md")] != 2 {
		t.Error("an instruction file edited was not read again")
	}
	if moved["hub"] == first["hub"] {
		t.Error("hub's hash did not move with its instruction file")
	}
	if moved["builder-2"] != first["builder-2"] {
		t.Error("builder-2's hash moved with another agent's instruction file")
	}
}

// loads is the wired reader, which counts the loads begun and the reads made
// in one and outside any.
type loads struct {
	spec.ConfigFiles
	begun, in, outside int
}

func (l *loads) Read(path string, limit int64) ([]byte, error) {
	l.outside++
	return l.ConfigFiles.Read(path, limit)
}

func (l *loads) ForOneLoad() spec.ConfigFiles {
	l.begun++
	return inLoad{ConfigFiles: l.ConfigFiles.ForOneLoad(), of: l}
}

type inLoad struct {
	spec.ConfigFiles
	of *loads
}

func (i inLoad) Read(path string, limit int64) ([]byte, error) {
	i.of.in++
	return i.ConfigFiles.Read(path, limit)
}

// Load and LoadRoster each read every file, the roster, the kinds' and
// agents' files beside it and machine.toml, through one ForOneLoad reader,
// so whom a file may belong to is looked up once for them all; the next
// load begins one of its own.
//
// What it costs when this fails: a quiet fleet's Engine looks this
// account's group up again for every file of the roster, a third of its CPU.
func TestALoadReadsEveryFileThroughOneReader(t *testing.T) { //nolint:paralleltest // serial: it swaps the wired config reader
	p, _ := keptRepo(t, map[string]string{
		"skein.toml": roster, "skein.md": "# acme\n", "kinds/builder.toml": "model = \"sonnet\"\n", "kinds/builder.md": "# Builder\n",
		"kinds/orchestrator.md": "# Orchestrator\n", "agents/hub.toml": "effort = \"high\"\n", "agents/hub.md": "# Hub\n",
		"machine.toml": "", "machine.md": "# box\n",
	})
	p.Dirs.Config = filepath.Dir(p.Machine)
	files, err := spec.WiredConfigFiles()
	must(t, err)
	for name, load := range map[string]func() error{
		"Load":       func() error { _, err := Load(p); return err },
		"LoadRoster": func() error { _, err := LoadRoster(p.Dirs, p.Roster); return err },
	} {
		l := &loads{ConfigFiles: files}
		restore := spec.RegisterConfigFiles(l)
		t.Cleanup(restore)
		must(t, load())
		if l.begun != 1 || l.outside != 0 || l.in < 3 {
			t.Errorf("%s began %d loads, with %d reads in one and %d outside: want one that holds every read", name, l.begun, l.in, l.outside)
		}
		must(t, load())
		if l.begun != 2 {
			t.Errorf("%s twice began %d loads, want each its own", name, l.begun)
		}
		restore()
	}
}

// What a kept tree's Resolve hands one caller is its own: a list, a table
// or a pointer it changes is not what the next caller gets, for every such
// field Effective has now or gains.
//
// What it costs when this fails: one command's change to an agent's
// resolved config (a deny added for a check, an env set) is read by every
// round and command after it, on settings no file holds.
func TestAKeptResolveHandsEachCallerItsOwnCopy(t *testing.T) {
	t.Parallel()
	var e domainroster.Effective
	v := reflect.ValueOf(&e).Elem()
	for _, f := range v.Fields() {
		switch f.Kind() {
		case reflect.Slice:
			f.Set(reflect.MakeSlice(f.Type(), 1, 1))
		case reflect.Map:
			f.Set(reflect.MakeMap(f.Type()))
			f.SetMapIndex(reflect.New(f.Type().Key()).Elem(), reflect.New(f.Type().Elem()).Elem())
		case reflect.Pointer:
			f.Set(reflect.New(f.Type().Elem()))
		}
	}
	c := reflect.ValueOf(e.Clone())
	for sf, a := range v.Fields() {
		name, b := sf.Name, c.FieldByIndex(sf.Index)
		if name == "Record" { // the roster's own, as every Resolve has always handed it
			continue
		}
		switch a.Kind() {
		case reflect.Slice, reflect.Map, reflect.Pointer:
			if b.IsNil() {
				t.Errorf("the copy's %s is nil", name)
			} else if a.Pointer() == b.Pointer() {
				t.Errorf("the copy's %s is the one kept", name)
			}
		}
	}

	p, _ := keptRepo(t, map[string]string{"skein.toml": roster, "kinds/builder.toml": "deny = [\"WebFetch\"]\n", "kinds/orchestrator.md": "# Orchestrator\n", "machine.toml": ""})
	var k keeper
	tr := keptLoad(t, &k, p)
	mine := resolve(t, tr, "builder-2")
	mine.Deny[0] = "Bash"
	mine.Sources["deny"][0].File = "elsewhere"
	if theirs := resolve(t, tr, "builder-2"); theirs.Deny[0] != "WebFetch" || theirs.Sources["deny"][0].File == "elsewhere" {
		t.Errorf("one caller's change reached the next: deny %v from %v", theirs.Deny, theirs.Sources["deny"])
	}
}

// Peek reads the config a kept tree holds and copies none of it, and says
// what Resolve says, of a tree that keeps nothing too.
//
// What it costs when this fails: each reader in a round copies every agent's
// deny lists, or a reader is told of another config than the start takes.
func TestPeekReadsTheKeptConfigWithoutACopy(t *testing.T) { //nolint:paralleltest // AllocsPerRun counts the whole process, so nothing runs beside it
	p, _ := keptRepo(t, map[string]string{"skein.toml": roster, "kinds/builder.toml": "deny = [\"Bash(ship *)\", \"Bash(sail *)\"]\n",
		"kinds/orchestrator.md": "# Orchestrator\n", "machine.toml": ""})
	var k keeper
	kept := keptLoad(t, &k, p)
	fresh, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range kept.Agents() {
		want := resolve(t, kept, a)
		for _, tr := range []*domainroster.Tree{kept, fresh} {
			if got, err := tr.Peek(a); err != nil || !reflect.DeepEqual(got, want) {
				t.Errorf("%s: %+v (%v), want %+v", a, got, err, want)
			}
		}
		if n := testing.AllocsPerRun(10, func() { _, _ = kept.Peek(a) }); n != 0 {
			t.Errorf("%s: a look at a kept config takes %v allocations", a, n)
		}
	}
	if _, err := kept.Peek("nobody"); err == nil {
		t.Error("a name the roster has not is read")
	}
}
