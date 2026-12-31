package rostertree

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/go-files/trust/trusttest"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/machine"
)

// judging is the wired reader with a refusal of its own for some files, at a
// Read and at a Judge alike: an owner or a group no test may set. It notes
// the loads begun, the files read and the files judged.
type judging struct {
	spec.ConfigFiles
	of *judged
}

type judged struct {
	mu            sync.Mutex
	refused       map[string]error
	begun         int
	read, checked map[string]int
}

func (j judging) refusal(path string) error {
	j.of.mu.Lock()
	defer j.of.mu.Unlock()
	return j.of.refused[path]
}

func (j judging) Read(path string, limit int64) ([]byte, error) {
	j.of.mu.Lock()
	j.of.read[path]++
	j.of.mu.Unlock()
	if err := j.refusal(path); err != nil {
		return nil, err
	}
	return j.ConfigFiles.Read(path, limit)
}

func (j judging) Judge(path string) error {
	j.of.mu.Lock()
	j.of.checked[path]++
	j.of.mu.Unlock()
	if err := j.refusal(path); err != nil {
		return err
	}
	return j.ConfigFiles.Judge(path)
}

func (j judging) ForOneLoad() spec.ConfigFiles {
	j.of.mu.Lock()
	j.of.begun++
	j.of.mu.Unlock()
	return judging{j.ConfigFiles.ForOneLoad(), j.of}
}

// forget starts the counts again, and refuses what refused holds from now.
func (j *judged) forget(refused map[string]error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.refused, j.begun, j.read, j.checked = refused, 0, map[string]int{}, map[string]int{}
}

// judge wires a judging reader for the test.
func judge(t *testing.T) *judged {
	t.Helper()
	files, err := spec.WiredConfigFiles()
	must(t, err)
	j := &judged{}
	j.forget(nil)
	t.Cleanup(spec.RegisterConfigFiles(judging{files, j}))
	return j
}

func judgedRepo(t *testing.T) (Paths, string) {
	t.Helper()
	p, root := keptRepo(t, map[string]string{
		"skein.toml": roster + "\n[record]\nkeep_days = 90\n", "skein.md": "# acme\n", "kinds/builder.toml": "model = \"sonnet\"\n", "kinds/builder.md": "# Builder\n",
		"kinds/orchestrator.md": "# Orchestrator\n", "agents/hub.toml": "effort = \"high\"\n", "agents/hub.md": "# Hub\n",
		"machine.toml": "", "machine.md": "# box\n",
	})
	return p, root
}

func said(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// A tree asked for again with nothing changed reads no file, and judges each
// one its load read, by one lookup of whom they may belong to. A file whose
// owner or whose group's members changed, which moves no print, is refused
// at the next use in Load's own words, and the kept tree is back in use once
// the file passes again.
//
// What it costs when this fails: a quiet fleet's Engine reads its config
// again each minute; or a file given to another account is run on for as
// long as nobody edits it.
func TestAJudgedTreeReadsNothingAndJudgesEveryFileItCameFrom(t *testing.T) { //nolint:paralleltest // serial: it swaps the wired config reader
	p, _ := judgedRepo(t)
	j := judge(t)
	var k keeper
	first, err := k.judged(p)
	must(t, err)
	from := slices.Sorted(maps.Keys(j.read))
	there := slices.DeleteFunc(slices.Clone(from), func(path string) bool { _, err := os.Stat(path); return err != nil })
	if len(there) != 9 {
		t.Fatalf("the first load read %v, want all nine files", there)
	}
	for range 3 {
		j.forget(nil)
		again, err := k.judged(p)
		must(t, err)
		if again != first || len(j.read) != 0 {
			t.Errorf("with nothing changed, the kept tree is handed back: %v, after reading %v", again == first, j.read)
		}
		if got := slices.Sorted(maps.Keys(j.checked)); !slices.Equal(got, from) || j.begun != 1 {
			t.Errorf("judged %v in %d loads, want in one each file read: %v", got, j.begun, from)
		}
	}
	for _, path := range from {
		j.forget(map[string]error{path: errors.New(filepath.Base(path) + " belongs to an account that is not trusted")})
		got, err := k.judged(p)
		want, wantErr := Load(p)
		if said(err) != said(wantErr) || got == first || j.read[path] == 0 {
			t.Errorf("%s refused: %q, the kept tree handed back: %v; Load says %q", path, said(err), got == first, said(wantErr))
		}
		if slices.Contains(there, path) && filepath.Ext(path) == extTOML && err == nil {
			t.Errorf("%s refused, and the tree loads", path)
		}
		if err == nil && resolve(t, got, "hub").Hash != resolve(t, want, "hub").Hash {
			t.Errorf("%s refused: the tree is not the one Load reads", path)
		}
		j.forget(nil)
		if again, err := k.judged(p); err != nil || again != first || len(j.read) != 0 {
			t.Errorf("%s put right: %v, the kept tree handed back: %v, after reading %v", path, err, again == first, j.read)
		}
	}
}

// An instruction file refused as the tree was read is read once it is put
// right, though nothing of its size, time or mode moved.
//
// What it costs when this fails: a card its owner was put right on stays
// unread in the kept tree until somebody edits it.
func TestAJudgedTreeWithAnUnreadCardIsLoadedAgain(t *testing.T) { //nolint:paralleltest // serial: it swaps the wired config reader
	p, _ := judgedRepo(t)
	j := judge(t)
	card := filepath.Join(filepath.Dir(p.Roster), "agents", "hub.md")
	j.forget(map[string]error{card: errors.New("not trusted")})
	var k keeper
	refused, err := k.judged(p)
	must(t, err)
	j.forget(nil)
	got, err := k.judged(p)
	must(t, err)
	want, err := Load(p)
	must(t, err)
	if h := resolve(t, got, "hub").Hash; h != resolve(t, want, "hub").Hash || h == resolve(t, refused, "hub").Hash {
		t.Error("the card put right is not in the tree handed back")
	}
}

// Through the build's own reader, a file others can write, and a file whose
// folder or a folder above the roster's others can write, is refused at the
// very next use in Load's own words. The folder above is in no print, so
// LoadKept, which only asks whether the files changed, still answers.
//
// What it costs when this fails: another account on the machine writes the
// roster skein runs on, and the Engine goes on as if it could not.
func TestAJudgedTreeIsRefusedWhereALoadIs(t *testing.T) { //nolint:paralleltest // serial: each case opens a name of the one repo and puts it back
	p, root := judgedRepo(t)
	repo := filepath.Dir(p.Roster)
	var k keeper
	first, err := k.judged(p)
	must(t, err)
	for what, path := range map[string]string{ //nolint:paralleltest // serial, as the test is
		"the roster": p.Roster, "a kind's file": filepath.Join(repo, "kinds", "builder.toml"), "machine.toml": p.Machine,
		"the agents' folder": filepath.Join(repo, "agents"), "the roster's folder": repo, "the folder above": root,
	} {
		t.Run(what, func(t *testing.T) {
			trusttest.Loosen(t, path, trusttest.OthersWrite)
			_, err := k.judged(p)
			_, want := Load(p)
			if u := (*machine.Untrusted)(nil); !errors.As(err, &u) || said(err) != said(want) {
				t.Errorf("opened to others: %v; Load says %v", err, want)
			}
			if path == root && keptLoad(t, &k, p) == nil {
				t.Error("LoadKept judges the folder above, so this case shows nothing LoadJudged adds")
			}
		})
		if again, err := k.judged(p); err != nil || !reflect.DeepEqual(again.Agents(), first.Agents()) {
			t.Errorf("%s put back: %v", what, err)
		}
	}
}

// LoadRosterJudged is LoadRoster's roster with no file read again while none
// changes, and its answer where a kind's file refuses the tree. A roster
// that is refused is its error.
//
// What it costs when this fails: the Engine keeps a fleet's detail for other
// than the days its roster says, or stops sweeping it for a kind's file.
func TestAJudgedRosterIsLoadRosters(t *testing.T) { //nolint:paralleltest // serial: it swaps the wired config reader
	p, _ := judgedRepo(t)
	p.Dirs.Config = filepath.Dir(p.Machine)
	j := judge(t)
	same := func(what string) {
		t.Helper()
		got, err := LoadRosterJudged(p.Dirs, p.Roster)
		must(t, err)
		want, err := LoadRoster(p.Dirs, p.Roster)
		must(t, err)
		gotDays, _ := got.KeepDays()
		wantDays, _ := want.KeepDays()
		if gotDays != 90 || wantDays != 90 || got.Version() != want.Version() || got.Launcher != want.Launcher || !reflect.DeepEqual(got.Clones, want.Clones) {
			t.Errorf("%s: %d days of version %s; LoadRoster says %d of %s", what, gotDays, got.Version(), wantDays, want.Version())
		}
	}
	same("read")
	j.forget(nil)
	if _, err := LoadRosterJudged(p.Dirs, p.Roster); err != nil || len(j.read) != 0 {
		t.Errorf("asked again with nothing changed: %v, after reading %v", err, j.read)
	}
	same("kept")
	j.forget(map[string]error{filepath.Join(filepath.Dir(p.Roster), "agents", "hub.toml"): errors.New("not trusted")})
	same("an agent's file refused")
	j.forget(map[string]error{p.Roster: errors.New("not trusted")})
	if _, err := LoadRosterJudged(p.Dirs, p.Roster); said(err) != "not trusted" {
		t.Errorf("the roster refused: %v", err)
	}
}

// The version of machine.toml is read once while the file stands, judged at
// each call, refused as a read is, and read again once it is edited.
//
// What it costs when this fails: the Engine reads machine.toml again for
// every fleet each minute; or a sweep's ledger line names a version that is
// not the one that set its days.
func TestMachinesVersionIsJudgedAtEachCallAndReadOnce(t *testing.T) { //nolint:paralleltest // serial: it swaps the wired config reader
	p, root := judgedRepo(t)
	j := judge(t)
	first, err := MachineVersion(p.Machine)
	must(t, err)
	j.forget(nil)
	if again, err := MachineVersion(p.Machine); err != nil || again != first || len(j.read) != 0 || j.checked[p.Machine] != 1 {
		t.Errorf("asked again with nothing changed: %q, %v, read %v, judged %v; want %q, judged once and not read", again, err, j.read, j.checked, first)
	}
	j.forget(map[string]error{p.Machine: errors.New("not trusted")})
	if v, err := MachineVersion(p.Machine); said(err) != "not trusted" {
		t.Errorf("machine.toml refused: %q, %v", v, err)
	}
	j.forget(nil)
	write(t, p.Machine, "cap = 3\n")
	agedBy(t, 30*time.Minute, root)
	if v, err := MachineVersion(p.Machine); err != nil || v == first {
		t.Errorf("machine.toml edited: still %q, %v", v, err)
	}
}
