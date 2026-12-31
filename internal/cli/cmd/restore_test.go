package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-console/ui"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/ask"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// fakeRestores is skein-database's restore and ledger, its restores recorded.
type fakeRestores struct {
	asked []string
	lines string
	fails error
}

func (f *fakeRestores) Restore(_ context.Context, name, backup string) (string, error) {
	f.asked = append(f.asked, name+" "+backup)
	return "/state/replaced", f.fails
}

func (f *fakeRestores) Ledger(_ context.Context, _, _ string, w io.Writer) error {
	_, err := io.WriteString(w, f.lines)
	return err
}

func (f *fakeRestores) LedgerAfter(ctx context.Context, project, machine string, _ uint64, w io.Writer) error {
	return f.Ledger(ctx, project, machine, w)
}

// A restore says where the replaced database is kept, the machine's database
// is restored without a roster's name, and one that did not finish ends
// failed in its words.
//
// What it costs when this fails: a restore that stopped half way reads as
// done, or the machine's database is asked for under a fleet's name.
func TestARestoreSaysWhatWasDone(t *testing.T) { //nolint:paralleltest // serial: it swaps the backups, restores and ledger, and con.DryRun()
	root := isolate.TempDir(t)
	d := paths.Dirs{Home: root, State: root, Config: root}
	file, folder := filepath.Join(root, "skein.toml"), filepath.Join(root, "backups")
	taken := time.Now().UTC().Add(-3 * time.Hour).Truncate(time.Second)
	acme, machine := "fleet-acme-"+taken.Format(spec.BackupStamp), "machine-"+taken.Format(spec.BackupStamp)
	if err := errors.Join(os.Mkdir(folder, 0o700),
		os.WriteFile(file, []byte("fleet = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 1\n[agents]\nhub = { kind = \"lead\", repo = \"me/acme\" }\n"), 0o600)); err != nil {
		t.Fatal(err)
	}
	database := &fakeRestores{}
	swap(t, &EngineBackups, func(string) spec.EngineBackups {
		return &fakeBackups{made: []spec.DatabaseBackup{{Database: "fleet-acme", Path: filepath.Join(folder, acme), Taken: taken},
			{Database: "machine", Path: filepath.Join(folder, machine), Taken: taken}}}
	})
	swap(t, &EngineRestores, func(string) spec.EngineRestores { return database })
	swap(t, &RestoreLedger, func(string) spec.EngineLedger { return database })
	run := func(o RestoreOptions) (string, int) {
		dryRun(t, true)
		o.File, o.From, o.Yes = file, folder, true
		return capture(t, func() int { return Restore(t.Context(), d, o) })
	}

	gap := func(at time.Time, why string) string {
		return fmt.Sprintf(`{"machine":"box","at":%q,"project":"acme","action":"gap","reason":%q}`+"\n", at.Format(time.RFC3339Nano), why)
	}
	database.lines = gap(taken, "an older restore") + gap(time.Now().UTC(), "set aside, not done: start builder-2")
	out, _ := run(RestoreOptions{Backup: acme})
	database.lines = ""
	if strings.Contains(out, "an older restore") {
		t.Errorf("the restore says an older one's line:\n%s", out)
	}
	if !slices.Equal(database.asked, []string{"acme " + filepath.Join(folder, acme)}) {
		t.Fatalf("the fleet's asked %v:\n%s", database.asked, out)
	}
	says(t, "the restore", out, "/state/replaced", "set aside, not done: start builder-2")
	database.asked = nil
	out, code := run(RestoreOptions{Machine: true, Backup: machine})
	if code != 0 || !slices.Equal(database.asked, []string{" " + filepath.Join(folder, machine)}) {
		t.Fatalf("the machine's database: code %d, asked %q:\n%s", code, database.asked, out)
	}
	says(t, "the machine's restore", out, "restored the machine's database")
	database.fails = errors.New("restored, but the ledger has no line for the gap")
	out, code = run(RestoreOptions{Backup: acme})
	if code == 0 || strings.Contains(out, "not restored") {
		t.Fatalf("a restore that did not finish: code %d:\n%s", code, out)
	}
	says(t, "a restore that did not finish", out, "did not finish", "no line for the gap")
}

// typesOnce is a person who types one answer and then is gone: a question
// asked again, as a wrong name is, ends the session's input.
type typesOnce struct {
	*ask.Person
	typed bool
}

func (p *typesOnce) Read(b []byte) (int, error) {
	if p.typed {
		return 0, io.EOF
	}
	p.typed = true
	return p.Person.Read(b)
}

// data restore names the backup, its age and the lines written after it, and
// restores once its name is typed. --yes alone takes no backup older than the
// database, and does beside the exact name, an older backup's too; with no
// terminal and no --yes it is a usage error that names the line, --dry-run
// changes nothing, and an agent is refused whatever it gave.
//
// What it costs when this fails: a slip of the finger, a script or an agent
// takes a fleet's record back to an old copy, and the lines since are gone.
func TestDataRestoreAsksForTheBackupsName(t *testing.T) {
	root := isolate.TempDir(t)
	d := paths.Dirs{Home: root, State: root, Config: root}
	file, folder := filepath.Join(root, "skein.toml"), filepath.Join(root, "backups")
	taken := time.Now().UTC().Add(-3 * time.Hour).Truncate(time.Second)
	name := func(at time.Time) string { return "fleet-acme-" + at.Format(spec.BackupStamp) }
	newest, old := name(taken), name(taken.Add(-48*time.Hour))
	machine := "machine-" + taken.Format(spec.BackupStamp)
	if err := errors.Join(os.Mkdir(folder, 0o700), os.WriteFile(filepath.Join(folder, old), nil, 0o600),
		os.WriteFile(file, []byte("fleet = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 1\n[agents]\nhub = { kind = \"lead\", repo = \"me/acme\" }\n"), 0o600)); err != nil {
		t.Fatal(err)
	}
	after := `{"at":"` + time.Now().UTC().Format(time.RFC3339) + `"}` + "\n"
	swap(t, &EngineBackups, func(string) spec.EngineBackups {
		return &fakeBackups{made: []spec.DatabaseBackup{{Database: "fleet-acme", Path: filepath.Join(folder, newest), Taken: taken},
			{Database: "machine", Path: filepath.Join(folder, machine), Taken: taken}}}
	})
	for _, c := range []struct {
		name, agent, lines string
		o                  RestoreOptions
		terminal           bool
		reply              string
		code               int
		from               string // the backup restored, "" for none
		says               []string
	}{
		{name: "the name typed", lines: after, terminal: true, reply: newest, from: newest, says: []string{"3 hours ago", "1 line of history written since"}},
		{name: "a wrong name typed", lines: after, terminal: true, reply: "yes", says: []string{"nothing restored"}},
		{name: "--yes over lines since", lines: after, o: RestoreOptions{Yes: true}, code: ending.Code(ending.Refused), says: []string{"--backup " + newest + " --yes"}},
		{name: "--yes and the name", lines: after, o: RestoreOptions{Yes: true, Backup: newest}, from: newest},
		{name: "--yes with nothing since", o: RestoreOptions{Yes: true}, from: newest},
		{name: "an older backup by name", lines: after, o: RestoreOptions{Yes: true, Backup: old}, from: old, says: []string{"2 days ago"}},
		{name: "a name that is no backup's", o: RestoreOptions{Yes: true, Backup: "fleet-acme.duckdb"}, code: ending.Code(ending.Failed), says: []string{"no backup of acme's database"}},
		{name: "a backup of another folder", o: RestoreOptions{Yes: true, Backup: filepath.Join(root, old)}, code: ending.Code(ending.Failed), says: []string{"no backup of acme's database"}},
		{name: "no terminal", lines: after, code: ending.Code(ending.Usage), says: []string{"--backup " + newest + " --yes"}},
		{name: "no terminal, the machine's", o: RestoreOptions{Machine: true}, code: ending.Code(ending.Usage), says: []string{"data restore --machine-db --backup " + machine + " --yes"}},
		{name: "--dry-run", lines: after, o: RestoreOptions{Preview: true}, says: []string{"nothing restored", newest}},
		{name: "--json", lines: after, o: RestoreOptions{JSON: true}, says: []string{`"linesSince": 1`, `"database": "fleet-acme"`}},
		{name: "--json and --yes", o: RestoreOptions{JSON: true, Yes: true}, code: ending.Code(ending.Usage), says: []string{"drop --yes"}},
		{name: "an agent", agent: "builder-2", o: RestoreOptions{Yes: true, Backup: newest}, code: ending.Code(ending.Refused), says: []string{"builder-2 is an agent"}},
		{name: "an agent's --dry-run", agent: "builder-2", o: RestoreOptions{Preview: true}, code: ending.Code(ending.Refused)},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("SKEIN_AGENT", c.agent)
			database := &fakeRestores{lines: c.lines}
			swap(t, &EngineRestores, func(string) spec.EngineRestores { return database })
			swap(t, &RestoreLedger, func(string) spec.EngineLedger { return database })
			c.o.File, c.o.From = file, folder
			run := func() int { return Restore(t.Context(), d, c.o) }
			var out string
			var code int
			if c.terminal {
				p := &ask.Person{Reply: func(string) (string, bool) { return c.reply, true }}
				useConsole(t, NewConsole(ui.On(ui.Terminal{Interactive: true, Accessible: true}), ui.In(&typesOnce{Person: p}), ui.Out(p), ui.Err(p)))
				code = run()
				out = p.Said()
			} else {
				dryRun(t, true)
				out, code = capture(t, run)
			}
			var want []string
			if c.from != "" {
				want = []string{"acme " + filepath.Join(folder, c.from)}
			}
			if code != c.code || !slices.Equal(database.asked, want) {
				t.Fatalf("code %d, want %d; restored %v, want %v:\n%s", code, c.code, database.asked, want, out)
			}
			says(t, c.name, out, c.says...)
		})
	}
}
