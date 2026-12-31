//go:build cgo

package main

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	engineprogram "github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A fleet's damaged file is named with its reason, and the machine's
// database beside it opens.
//
// What it costs when this fails: one damaged file keeps every fleet of the
// machine from its rows.
func TestADamagedFileStopsNoOther(t *testing.T) {
	t.Parallel()
	h := newHome(t)
	file, err := h.dirs.FleetDatabase("acme")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(strings.Repeat("not a database\n", 1000)), 0o600); err != nil {
		t.Fatal(err)
	}
	c, _ := up(t, h.starter(t))
	if err := c.Open(t.Context(), "fleet-acme"); err == nil {
		t.Error("a damaged file opened")
	}
	if err := c.Open(t.Context(), "machine"); err != nil {
		t.Errorf("the machine's database beside it: %v", err)
	}
	if err := c.Open(t.Context(), "fleet-tidy"); err == nil || !strings.Contains(err.Error(), "no such database") {
		t.Errorf("a fleet with no database: %v", err)
	}
	got, err := c.Health(t.Context())
	if err != nil || len(got.Broken) != 1 || got.Broken[0].Name != "fleet-acme" || got.Broken[0].Reason == "" {
		t.Errorf("its health names %+v broken, %v, want fleet-acme alone, with why", got.Broken, err)
	}
}

// A person's order over the socket backs a database up and compacts it, and
// the newest backup of a fleet whose file is damaged is named all the same.
//
// What it costs when this fails: no backup can be ordered of the program that
// holds the databases, or a person with a damaged file isn't told of the
// backup that would mend it.
func TestAPersonOrdersABackupAndACompaction(t *testing.T) {
	t.Parallel()
	h := newHome(t)
	c, _ := up(t, h.starter(t))
	folder := filepath.Join(filepath.Dir(h.dirs.State), "backups")
	order := func(name, what string, into any, args ...any) {
		t.Helper()
		m := spec.DatabaseMessage{Version: spec.DatabaseMessagesVersion, Name: what}
		for _, v := range args {
			raw, err := spec.WriteDatabaseValue(v)
			if err != nil {
				t.Fatal(err)
			}
			m.Args = append(m.Args, raw)
		}
		a, err := c.To(name)(t.Context(), m)
		if err != nil || a.Refused != nil || len(a.Results) != 1 {
			t.Fatalf("%s of %s came to %+v, %v", what, name, a, err)
		}
		if err := spec.ReadDatabaseValue(a.Results[0], into); err != nil {
			t.Fatal(err)
		}
	}
	var made, last spec.DatabaseBackup
	order("machine", "Backup", &made, folder, 1)
	if _, err := os.Stat(made.Path); err != nil || made.Error != "" {
		t.Fatalf("the backup is %+v, %v", made, err)
	}
	if order("machine", "LastBackup", &last, folder); last.Path != made.Path || last.Taken.IsZero() {
		t.Errorf("the newest backup is %+v, want %s", last, made.Path)
	}
	var got spec.Compacted
	if order("machine", "Compact", &got); got.Blocks == 0 && got.Skipped == "" {
		t.Errorf("the compaction answers %+v, want what it did or why it did not run", got)
	}

	file, err := h.dirs.FleetDatabase("acme")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(strings.Repeat("not a database\n", 1000)), 0o600); err != nil {
		t.Fatal(err)
	}
	older := filepath.Join(folder, "fleet-acme-"+time.Date(2026, 12, 1, 6, 0, 0, 0, time.UTC).Format(spec.BackupStamp))
	if err := os.WriteFile(older, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if order("fleet-acme", "LastBackup", &last, folder); last.Path != older {
		t.Errorf("the damaged fleet's newest backup is %+v, want %s", last, older)
	}
}

// With the settings an Engine wrote and said are right, the program backs
// the machine's database up by itself.
//
// What it costs when this fails: the databases are held by a program that
// never backs them up, and a person learns it when they need a backup.
func TestItBacksUpOnTheScheduleTheEngineWrote(t *testing.T) {
	t.Parallel()
	h := newHome(t)
	bin := isolate.TempDir(t)
	h.exe = filepath.Join(bin, "skein-database")
	eng := engineprogram.Beside(h.exe)
	for _, to := range []string{h.exe, eng} {
		if err := os.Link(itself(t), to); err != nil {
			t.Fatal(err)
		}
	}
	up(t, h.starter(t))
	folder := filepath.Join(filepath.Dir(h.dirs.State), "backups")
	c := exec.Command(eng, asEngine, h.dirs.State, folder) //nolint:gosec,noctx // this test binary, ended below
	c.Env = append(testkit.Clean(os.Environ()), h.own...)
	out, err := c.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = c.Process.Kill(), c.Wait() }) // it may have ended
	if said, err := bufio.NewReader(out).ReadString('\n'); strings.TrimSpace(said) != asEngine {
		t.Fatalf("the Engine said %q, %v", said, err)
	}
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for end := time.After(hang); ; {
		made, err := filepath.Glob(filepath.Join(folder, "machine-*"))
		if err != nil {
			t.Fatal(err)
		}
		if len(made) > 0 {
			return
		}
		select {
		case <-tick.C:
		case <-end:
			t.Fatal("no backup was made")
		}
	}
}
