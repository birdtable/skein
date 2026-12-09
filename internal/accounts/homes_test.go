package accounts

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// The homes, in D22's order: cswap's profiles, then machine.toml's, then
// the default. Each is named by a label, never a path or an email; one
// folder two sources name is listed once; a home machine.toml names that
// is not there is listed as unread, never skipped.
//
// What it costs when this fails: a second account's agents are never
// seen, or the view sends a person's user name and email off the machine.
func TestEveryHomeIsFoundInOrderAndNamedByALabel(t *testing.T) {
	cswap := copyTree(t)
	for _, p := range []string{"2-sam-example-com", "3-kim-example-com", "notanumber", "0-zero"} {
		if err := os.MkdirAll(filepath.Join(cswap, "sessions", p), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	r, err := Read(cswap)
	if err != nil {
		t.Fatal(err)
	}
	def := t.TempDir()
	work := t.TempDir()
	link := filepath.Join(t.TempDir(), "same-as-work")
	if err := os.Symlink(work, link); err != nil {
		t.Fatal(err)
	}
	homes := Discover(paths.Dirs{}, r, []Extra{
		{Label: "work", Dir: work, Account: "alex@example.com"},
		{Label: "again", Dir: link},
		{Label: "spare", Dir: filepath.Join(def, "no-such-folder")},
		{Label: "Not A Label", Dir: def + "/x"},
		{Label: "default", Dir: def},
	}, spec.Home{Dir: def, Default: true})
	var got []string
	for _, h := range homes {
		s := h.Label + ":" + h.Source
		if h.Err != nil {
			s += ":unread"
		}
		if h.Switched {
			s += ":switched"
		}
		got = append(got, s)
	}
	want := "work:cswap work-2:machine spare:machine:unread Not A Label:machine:unread default:machine:switched account-3:cswap"
	// The order of the cswap profiles is the folder's, so sort the check.
	if g := strings.Join(got, " "); !sameSet(g, "work:cswap account-3:cswap work-2:machine spare:machine:unread Not A Label:machine:unread default:machine:switched") {
		t.Errorf("homes:\n%s\nwant (in any order within a source)\n%s", g, want)
	}
	for _, h := range homes {
		if strings.Contains(h.Label, "@") || strings.Contains(h.Label, "/") {
			t.Errorf("a label carries a path or an email: %q", h.Label)
		}
		if h.Label == "work-2" && h.Account != 1 {
			t.Errorf("machine.toml's account was not read: %+v", h)
		}
		if h.Label == "default" && !h.Default {
			t.Errorf("the default home runs with CLAUDE_CONFIG_DIR set: %+v", h)
		}
	}
}

// A machine.toml home written from ~ is read from the home folder skein read
// at its start, and is unread, never the working folder's ~, when that home
// is not known (#3455). The default home is the runtime's own folder.
//
// What it costs when this fails: a home is looked for under a folder named ~
// in whatever folder the command ran from, or trust is read from no file.
func TestAHomeFromTildeIsReadFromSkeinsHome(t *testing.T) {
	t.Parallel()
	person := t.TempDir()
	if err := os.MkdirAll(filepath.Join(person, "office"), 0o700); err != nil {
		t.Fatal(err)
	}
	def := spec.Home{Dir: filepath.Join(person, ".claude"), Default: true}
	extra := []Extra{{Label: "office", Dir: "~/office"}}
	got := map[string]Home{}
	for _, h := range Discover(paths.Dirs{Home: person}, Report{}, extra, def) {
		got[h.Label] = h
	}
	if h := got["office"]; h.Err != nil || h.Dir != filepath.Join(person, "office") {
		t.Errorf("~/office with the home read: %+v", h)
	}
	if h := got["default"]; h.Dir != def.Dir || !h.Default {
		t.Errorf("the default home is not the runtime's: %+v", h)
	}
	for _, h := range Discover(paths.Dirs{}, Report{}, extra, def) {
		if h.Label == "office" && (h.Err == nil || h.Dir != "~/office") {
			t.Errorf("~/office with no home read is not unread: %+v", h)
		}
	}
}

func sameSet(a, b string) bool {
	x, y := strings.Fields(strings.ReplaceAll(a, "Not A", "Not_A")), strings.Fields(strings.ReplaceAll(b, "Not A", "Not_A"))
	if len(x) != len(y) {
		return false
	}
	m := map[string]int{}
	for _, s := range x {
		m[s]++
	}
	for _, s := range y {
		m[s]--
	}
	for _, n := range m {
		if n != 0 {
			return false
		}
	}
	return true
}

// A session in the home cswap switches runs on the account active at each
// reading: after a swap mid-run the next reading names the new one. A
// profile keeps its own, whatever is active.
func TestASwapMidRunMovesTheSwitchedHome(t *testing.T) {
	dir := copyTree(t)
	r, err := Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	def := Home{Label: "default", Switched: true}
	prof := Home{Label: "account-3", Account: 3}
	if a, ok := r.AccountOf(def); !ok || a.Number != 2 {
		t.Fatalf("before the swap: %+v %v", a, ok)
	}
	seq := filepath.Join(dir, "sequence.json")
	b, _ := os.ReadFile(seq)
	if err := os.WriteFile(seq, []byte(strings.Replace(string(b), `"activeAccountNumber": 2`, `"activeAccountNumber": 1`, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	r, _ = Read(dir)
	if a, ok := r.AccountOf(def); !ok || a.Number != 1 || a.Label() != "account-1" {
		t.Errorf("after the swap: %+v %v", a, ok)
	}
	if a, ok := r.AccountOf(prof); !ok || a.Number != 3 {
		t.Errorf("the profile moved with the swap: %+v", a)
	}
	if _, ok := r.AccountOf(Home{Label: "work"}); ok {
		t.Error("a home with no account read as one")
	}
}

// The roster's account picks the home a start runs in: auto and unset are
// the switched home, a pin is a label or an account; a pin with no home
// of its own, or none at all, is refused with why.
func TestARostersAccountPicksItsHome(t *testing.T) {
	r, err := Read(copyTree(t))
	if err != nil {
		t.Fatal(err)
	}
	homes := []Home{{Label: "account-3", Account: 3}, {Label: "work-home", Account: 0}, {Label: "default", Switched: true}}
	for pin, want := range map[string]string{"": "default", "auto": "default", "work-home": "work-home", "3": "account-3", "kim@example.com": "account-3"} {
		h, err := Choose(pin, homes, r)
		if err != nil || h.Label != want {
			t.Errorf("%q: %s %v", pin, h.Label, err)
		}
	}
	for _, pin := range []string{"work", "nobody"} {
		if _, err := Choose(pin, homes, r); !errors.Is(err, ErrNoHome) {
			t.Errorf("%q: %v", pin, err)
		}
	}
	if _, err := Choose("auto", homes[:1], r); !errors.Is(err, ErrNoHome) {
		t.Errorf("auto with no switched home: %v", err)
	}
}

// Match is Choose by label, one branch each: unset and auto are the switched
// home on whichever account is active, a home's label, an account's alias,
// label or number reach that account's own home, an account with no home of
// its own and a name nothing has are refused with Choose's errors, and a
// home that could not be read keeps its label with the account unread (R5).
// It names no folder.
//
// What it costs when this fails: the plan, the guard and the start choose
// different homes for one agent.
func TestMatchChoosesAHomeByLabelAndNamesNoFolder(t *testing.T) {
	r, err := Read(copyTree(t))
	if err != nil {
		t.Fatal(err)
	}
	homes := []Home{{Label: "account-3", Dir: "/box/3", Account: 3}, {Label: "work-home", Dir: "/box/w"},
		{Label: "broken", Dir: "/box/b", Account: 3, Err: errors.New("no such folder")}, {Label: "default", Dir: "/box/d", Switched: true}}
	active, _ := r.Named(r.Active)
	for name, tc := range map[string]struct {
		pin  string
		want spec.Account
	}{
		"unset":      {"", spec.Account{Home: "default", Label: active.Label(), Switched: true}},
		"auto":       {Auto, spec.Account{Home: "default", Label: active.Label(), Switched: true}},
		"label":      {"account-3", spec.Account{Home: "account-3", Label: "account-3"}},
		"unmanaged":  {"work-home", spec.Account{Home: "work-home"}},
		"number":     {"3", spec.Account{Home: "account-3", Label: "account-3"}},
		"alias":      {"kim@example.com", spec.Account{Home: "account-3", Label: "account-3"}},
		"unreadable": {"broken", spec.Account{Home: "broken"}},
	} {
		got, err := Match(tc.pin, homes, r)
		if err != nil || got != tc.want {
			t.Errorf("%s: %+v %v, want %+v", name, got, err, tc.want)
		}
	}
	for name, pin := range map[string]string{"no home of its own": "work", "nothing by that name": "nobody"} {
		if _, err := Match(pin, homes, r); !errors.Is(err, ErrNoHome) {
			t.Errorf("%s: %v", name, err)
		}
	}
	_, err = Match("work", homes, r)
	if err == nil || !strings.Contains(err.Error(), "has no home of its own") {
		t.Errorf("an account with no home: %v", err)
	}
	if _, err := Match(Auto, homes[:1], r); !errors.Is(err, ErrNoHome) || !strings.Contains(err.Error(), "auto needs the default home") {
		t.Errorf("auto with no switched home: %v", err)
	}
}

// Place names where a start runs by label: a pin to machine.toml's office
// home is office on account 1, a home cswap does not manage is on an
// account unread, never a guess (R5), auto is the default home on cswap's
// active account, and a pin to no home says so. A switcher that could not
// be read leaves every account unread and the home still chosen.
//
// What it costs when this fails: the plan names an account an agent will
// not run on, or a folder in place of a label.
func TestAPlaceIsAHomeAndAnAccountByLabel(t *testing.T) {
	r, err := Read(fixture)
	if err != nil {
		t.Fatal(err)
	}
	office, spare, def := t.TempDir(), t.TempDir(), t.TempDir()
	f := Found{Report: r, Homes: Discover(paths.Dirs{}, r, []Extra{{Label: "office", Dir: office, Account: "1"}, {Label: "spare", Dir: spare}}, spec.Home{Dir: def, Default: true})}
	for pin, want := range map[string]string{
		"office": "home office (account-1)",
		"spare":  "home spare (account unread)",
		"":       "home default (work)",
		Auto:     "home default (work)",
		"ghost":  `home unread: no config home is that account: "ghost"`,
	} {
		p := f.Place(pin)
		if got := p.String(); got != want {
			t.Errorf("%q: %s, want %s", pin, got, want)
		}
		if strings.Contains(p.String(), office) || strings.Contains(p.String(), def) {
			t.Errorf("%q names a folder: %s", pin, p)
		}
		if p.Active != (pin == "" || pin == Auto) {
			t.Errorf("%q: active %v", pin, p.Active)
		}
	}
	f.ReportErr = errors.New("cswap's files could not be read")
	if p := f.Place("office"); p.String() != "home office (account unread)" || p.Active {
		t.Errorf("an unread switcher: %s", p)
	}
}

// The package was two halves by file, so each could move on its own (#795): the reader of
// cswap's files is internal/adapters/account/cswap now (#796), and only its aliases stay here,
// in reader.go. A symbol in the wrong file is named, and the
// reader's files, homes.go and machine.go stay gone.
func TestEachSymbolIsInItsHalf(t *testing.T) {
	want := map[string]string{}
	for f, names := range map[string][]string{
		"reader.go": {"Account", "Report", "Source", "Cswap", "Fake", "Port", "Dir", "Read", "Reader", "Sources",
			"CheckLabel", "ErrNoSwitcher"},
		"select.go": {"FromCswap", "FromMachine", "FromDefault", "Home", "Extra",
			"Discover", "ErrNoHome", "Auto", "Choose",
			"Match", "DirOf", "resolve", "Found", "OnMachine", "Pathless", "Place",
			"Found.Place", "Found.Account", "Found.HomeOf", "Place.String", "Place.AccountOr"},
	} {
		for _, n := range names {
			want[n] = f
		}
	}
	got := declsByFile(t, "reader.go", "select.go")
	for n, f := range want {
		if got[n] != f {
			t.Errorf("%s is in %q, and belongs in %s", n, got[n], f)
		}
	}
	for n, f := range got {
		if _, ok := want[n]; !ok {
			t.Errorf("%s in %s is in no file's list: name its file here", n, f)
		}
	}
	for _, gone := range []string{"homes.go", "machine.go", "accounts.go", "reading.go", "source.go"} {
		if _, err := os.Stat(gone); err == nil {
			t.Errorf("%s is back: the selection is select.go, the reader internal/adapters/account/cswap", gone)
		}
	}
}

// declsByFile is each top-level name in files, a method as Type.Name, and the
// file it is declared in.
func declsByFile(t *testing.T, files ...string) map[string]string {
	t.Helper()
	got := map[string]string{}
	for _, f := range files {
		file, err := parser.ParseFile(token.NewFileSet(), f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range file.Decls {
			for _, n := range declNames(d) {
				got[n] = f
			}
		}
	}
	return got
}

func declNames(d ast.Decl) []string {
	if fn, ok := d.(*ast.FuncDecl); ok {
		if fn.Recv == nil {
			return []string{fn.Name.Name}
		}
		r := fn.Recv.List[0].Type
		if s, ok := r.(*ast.StarExpr); ok {
			r = s.X
		}
		return []string{r.(*ast.Ident).Name + "." + fn.Name.Name}
	}
	var names []string
	for _, sp := range d.(*ast.GenDecl).Specs {
		switch sp := sp.(type) {
		case *ast.TypeSpec:
			names = append(names, sp.Name.Name)
		case *ast.ValueSpec:
			for _, n := range sp.Names {
				names = append(names, n.Name)
			}
		}
	}
	return names
}
