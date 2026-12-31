//go:build cgo

package acceptance

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A person backs up and restores through the built programs, the running
// skein-engine holding the databases: with a folder and no interval in the
// machine file the Engine writes no backup of its own, and a dry run none;
// backup writes one file for the machine's database and one for the
// fleet's; doctor names both, and each database's record version; restore plans, then puts the fleet's back, with
// one gap line on its ledger's chain, which verify holds whole; data says
// each database and its backup; data restore --yes takes an older backup only
// by its name; data export --to writes the fleet's tables to a folder
// elsewhere; and restore --machine-db puts the machine's back.
//
// What it costs when this fails: every part of backup and restore passes its
// own test, and the day a database is lost there is no command that brings
// it back.
func TestABackupIsRestoredByTheCommands(t *testing.T) {
	t.Parallel()
	dir, env, run := unkeptFleetMachine(t)
	folder := filepath.Join(isolate.TempDir(t), "backups")
	backupFolder(t, env[clitest.VarConfig], folder) // before the Engine starts, which reads it then
	enginetest.Start(t, dir, env)
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	pushed(t, filepath.Join(env[clitest.VarData], "skein", "tidy", "agents", "builder-1"))
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	if r := run("fleet", "init"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("fleet", "start"); r.Code != 0 || !strings.Contains(r.Out(), "1 started") {
		t.Fatalf("up: exit %d:\n%s", r.Code, r.Out())
	}
	keptByTheEngine(t, dir, env, run)
	client := engineclient.AtSocket(filepath.Join(env[clitest.VarState], "skein"))
	// The fleet's chain has its first lines once the worker's round is in.
	for r := run("fleet", "history", "--check"); !strings.Contains(r.Stdout, "the chain whole"); r = run("fleet", "history", "--check") {
		select {
		case <-ctx.Done():
			t.Fatalf("verify never read a chain: exit %d:\n%s\nthe Engine said:\n%s", r.Code, r.Out(), enginetest.Output(env))
		case <-time.After(200 * time.Millisecond):
		}
	}

	says := func(step string, r clitest.Result, want ...string) {
		t.Helper()
		if r.Code != 0 {
			t.Fatalf("%s: exit %d:\n%s\nthe Engine said:\n%s", step, r.Code, r.Out(), enginetest.Output(env))
		}
		for _, w := range want {
			if !strings.Contains(r.Out(), w) {
				t.Errorf("%s does not say %q:\n%s", step, w, r.Out())
			}
		}
	}
	// The dry run's exit is not 0 (it needs a person), so its words are read.
	if r := run("data", "backup", "--dry-run"); !strings.Contains(r.Out(), "dry run, nothing written") {
		t.Errorf("backup's plan: exit %d:\n%s", r.Code, r.Out())
	}
	if found, err := os.ReadDir(folder); len(found) != 0 {
		t.Fatalf("with no interval and no the backups' folder holds %v, %v", found, err)
	}
	says("backup", run("data", "backup"), "backed up 2 databases")
	machine, fleet := oneBackup(t, folder, "machine"), oneBackup(t, folder, "fleet-tidy")
	doctor := run("doctor") // its exit is the whole machine's, not the backups'
	for _, want := range []string{"backup of machine: ", machine, "backup of fleet-tidy: ", fleet, "database machine: record version ", "database fleet-tidy: record version "} {
		if !strings.Contains(doctor.Out(), want) {
			t.Errorf("doctor does not say %q: exit %d:\n%s", want, doctor.Code, doctor.Out())
		}
	}

	if r := run("data", "restore", "--dry-run"); !strings.Contains(r.Out(), "in the place of tidy's database") ||
		!strings.Contains(r.Out(), "written since it was taken") || !strings.Contains(r.Out(), "nothing restored") {
		t.Errorf("restore's plan: exit %d:\n%s", r.Code, r.Out())
	}
	says("restore by name", run("data", "restore", "--backup", filepath.Base(fleet), "--yes"), "the replaced database is kept at ", "the chain whole", "restored tidy's database")
	var chain bytes.Buffer
	if err := client.Ledger(ctx, "tidy", "", &chain); err != nil {
		t.Fatalf("tidy's ledger: %v\n%s", err, enginetest.Output(env))
	}
	taken, err := time.Parse("20060102T150405Z.duckdb", strings.TrimPrefix(filepath.Base(fleet), "fleet-tidy-"))
	if err != nil {
		t.Fatalf("when %s was taken: %v", fleet, err)
	}
	gap := "restored from the backup of " + taken.Format(time.RFC3339)
	// the Engine's restart before the backup leaves a gap line of its own
	restores := 0
	for l := range strings.SplitSeq(chain.String(), "\n") {
		if strings.Contains(l, `"action":"gap"`) && strings.Contains(l, gap) {
			restores++
		}
	}
	if restores != 1 {
		t.Errorf("tidy's ledger has %d gap lines saying %q, want 1:\n%s", restores, gap, chain.String())
	}
	says("fleet history --check", run("fleet", "history", "--check"), "the chain whole")

	says("data --json", run("data", "--json"), `"database": "machine"`, `"database": "fleet-tidy"`, `"taken"`)
	name := filepath.Base(fleet)
	if r := run("data", "restore", "--yes"); r.Code != 5 || !strings.Contains(r.Out(), "--backup "+name) {
		t.Errorf("data restore --yes over newer lines: exit %d, want 5, naming the backup:\n%s", r.Code, r.Out())
	}
	says("a second restore by name", run("data", "restore", "--backup", name, "--yes"), "the chain whole", "restored tidy's database")
	out := filepath.Join(isolate.TempDir(t), "exports")
	says("data export --to", run("data", "export", "--fleet", "tidy", "--to", out), "rows, checked")
	if made, err := filepath.Glob(filepath.Join(out, "tidy-*Z", "data", "manifest.json")); err != nil || len(made) != 1 {
		t.Errorf("the export's manifest in %s: %v, %v; want one", out, made, err)
	}

	says("restore --machine-db by name", run("data", "restore", "--machine-db", "--backup", filepath.Base(machine), "--yes"), "the replaced database is kept at ", "restored the machine's database")
	enginetest.Stop(t, env)
}

// backupFolder adds [backup] to, and no interval, to the machine file under
// config.
func backupFolder(t *testing.T, config, folder string) {
	t.Helper()
	conf := filepath.Join(config, "skein")
	if err := os.MkdirAll(conf, 0o700); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(filepath.Join(conf, "machine.toml"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString("\n[backup]\nto = '" + folder + "'\n")
	if cerr := f.Close(); err != nil || cerr != nil {
		t.Fatal(err, cerr)
	}
}

// oneBackup is the one backup of database in folder.
func oneBackup(t *testing.T, folder, database string) string {
	t.Helper()
	found, err := filepath.Glob(filepath.Join(folder, database+"-*Z.duckdb"))
	if err != nil || len(found) != 1 {
		t.Fatalf("the backups of %s in %s: %v, %v; want one", database, folder, found, err)
	}
	return found[0]
}
