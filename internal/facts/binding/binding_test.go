package binding

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A binding is written whole, 0600 in folders 0700,
// read back as written, and a missing one is told apart from a broken one:
// missing is a reading, broken is unread.
//
// What it costs when this fails: another login reads which session is
// which, or an agent whose binding is corrupt shows as not started.
func TestABindingIsPrivateAndReadBackAsWritten(t *testing.T) {
	root := t.TempDir()
	d := paths.Dirs{State: root}
	if _, err := Read(d, "acme", "hub"); !errors.Is(err, ErrNone) {
		t.Fatalf("a missing binding: %v", err)
	}
	pid := 4101
	at := time.Date(2026, 10, 21, 9, 0, 0, 0, time.UTC)
	want := Binding{Project: "acme", Agent: "hub", SessionID: "s-1", Cwd: "/w/acme/hub", PID: &pid, PIDStart: "123", Source: "startup", At: at}
	if err := Write(d, want); err != nil {
		t.Fatal(err)
	}
	got, err := Read(d, "acme", "hub")
	if err != nil || got.SessionID != "s-1" || got.PID == nil || *got.PID != 4101 || !got.At.Equal(at) || got.Schema != Schema {
		t.Errorf("%+v %v", got, err)
	}
	path, _ := paths.BindingIn(d.State, "acme", "hub")
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("the binding is %v, %v", fi.Mode().Perm(), err)
	}
	for dir := filepath.Dir(path); dir != root; dir = filepath.Dir(dir) {
		if fi, err := os.Stat(dir); err != nil || fi.Mode().Perm() != 0o700 {
			t.Errorf("%s is %v, %v", dir, fi.Mode().Perm(), err)
		}
	}
	if err := os.WriteFile(path, []byte(`{"schema":`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(d, "acme", "hub"); err == nil || errors.Is(err, ErrNone) {
		t.Errorf("a broken binding read as %v", err)
	}
	if err := os.WriteFile(path, []byte(`{"schema":9}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(d, "acme", "hub"); err == nil {
		t.Error("a binding of another schema was read")
	}
}

// A name from the environment is not written: the path is the kernel's to
// refuse (paths.Binding), and a write takes its refusal.
func TestABindingIsWrittenOnlyForRosterNames(t *testing.T) {
	d := paths.Dirs{State: t.TempDir()}
	for _, c := range [][2]string{{"acme", "../hub"}, {"../acme", "hub"}, {"acme", ""}, {"Acme", "hub"}, {"acme", "hub/x"}} {
		if err := Write(d, Binding{Project: c[0], Agent: c[1]}); err == nil {
			t.Errorf("%q %q was written", c[0], c[1])
		}
	}
}

// Schema 2 carries the home, the account and who chose it; a schema 1
// binding still reads, with them unread, never as the default home. A
// completed stop turns a command's choice into the roster's and nothing else.
//
// What it costs when this fails: a change of licence can't be told from none,
// or an old binding refuses every reader.
func TestABindingSaysWhichAccountItRunsOn(t *testing.T) {
	d := paths.Dirs{State: t.TempDir()}
	want := Binding{Project: "acme", Agent: "hub", SessionID: "s-1", Home: "work", Account: "work", AccountBy: AccountByCommand}
	if err := Write(d, want); err != nil {
		t.Fatal(err)
	}
	got, err := Read(d, "acme", "hub")
	if err != nil || got.Schema != 2 || got.Home != "work" || got.Account != "work" || got.AccountBy != AccountByCommand {
		t.Fatalf("%+v %v", got, err)
	}
	if err := ClearAccountBy(d, "acme", "hub"); err != nil {
		t.Fatal(err)
	}
	if got, _ = Read(d, "acme", "hub"); got.AccountBy != AccountByRoster || got.Home != "work" || got.SessionID != "s-1" {
		t.Errorf("cleared: %+v", got)
	}
	if err := ClearAccountBy(d, "acme", "nobody"); err != nil {
		t.Errorf("no binding: %v", err)
	}
	path, _ := paths.BindingIn(d.State, "acme", "hub")
	if err := os.WriteFile(path, []byte(`{"schema":1,"project":"acme","agent":"hub","sessionId":"s-0","at":"2026-10-21T09:00:00Z"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	old, err := Read(d, "acme", "hub")
	if err != nil || old.SessionID != "s-0" || old.Home != "" || old.Account != "" || old.AccountBy != "" {
		t.Errorf("schema 1: %+v %v", old, err)
	}
	if err := ClearAccountBy(d, "acme", "hub"); err != nil {
		t.Fatal(err)
	}
	if again, _ := Read(d, "acme", "hub"); again.Schema != 1 {
		t.Errorf("a binding with no command's choice was rewritten: %+v", again)
	}
}

// A session.json written by v0.1.10, schema 2, is read
// unchanged by this package, every field, and a binding written now is
// that file byte for byte, so an installed v0.1.10 reads it back too. The
// fixture is the layout v0.1.10's hook writes, with made-up values.
//
// What it costs when this fails: every agent bound by the installed skein
// reads as unread, or not started, to the new one, or the other way round.
func TestSchema2(t *testing.T) {
	d := paths.Dirs{State: t.TempDir()}
	old, err := os.ReadFile("testdata/session-v0.1.10.json")
	if err != nil {
		t.Fatal(err)
	}
	path, err := paths.BindingIn(d.State, "acme", "builder-2")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, old, 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := Read(d, "acme", "builder-2")
	if err != nil {
		t.Fatal(err)
	}
	if got.PID == nil || *got.PID != 4101 || got.PIDStart != "Wed Oct 21 09:00:00 2026" {
		t.Errorf("the pid case: %v, %q", got.PID, got.PIDStart)
	}
	at := time.Date(2026, 10, 21, 9, 0, 0, 123456000, time.UTC)
	if got.Schema != 2 || got.SessionID != "5b0e8a52-6f1d-4c3e-9a77-1f2e3d4c5b6a" || got.Cwd != "/w/acme/builder-2" || got.Source != "startup" ||
		got.Config != "sha256:c0ffee" || got.Home != "work" || got.Account != "work" || got.AccountBy != AccountByRoster || !got.At.Equal(at) ||
		!strings.HasSuffix(got.Transcript, "5b0e8a52-6f1d-4c3e-9a77-1f2e3d4c5b6a.jsonl") {
		t.Errorf("read as %+v", got)
	}
	if err := Write(d, got); err != nil {
		t.Fatal(err)
	}
	now, err := os.ReadFile(path) //nolint:gosec // the test's own state folder
	if err != nil {
		t.Fatal(err)
	}
	if string(now) != string(old) {
		t.Errorf("the compatibility case: written now\n%s\nwhere v0.1.10 wrote\n%s", now, old)
	}
}

// A binding written with a run id holds it as runId, one
// written without holds no runId at all, and a schema 1 binding, which
// never had one, still reads, its run unread: never a made-up id.
//
// What it costs when this fails: a stop or a park in another process
// cannot say which run the session it closes belonged to.
func TestBindingRunID(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	if err := Write(d, Binding{Project: "acme", Agent: "hub", SessionID: "s-1", RunID: "01JDQ8Z4XKV3MW0000000000AA"}); err != nil {
		t.Fatal(err)
	}
	if got, err := Read(d, "acme", "hub"); err != nil || got.RunID != "01JDQ8Z4XKV3MW0000000000AA" {
		t.Fatalf("with a run: %+v %v", got, err)
	}
	if err := Write(d, Binding{Project: "acme", Agent: "hub", SessionID: "s-2"}); err != nil {
		t.Fatal(err)
	}
	path, _ := paths.BindingIn(d.State, "acme", "hub")
	b, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(b), "runId") {
		t.Errorf("a binding with no run names one: %s %v", b, err)
	}
	if err := os.WriteFile(path, []byte(`{"schema":1,"project":"acme","agent":"hub","sessionId":"s-0","at":"2026-10-21T09:00:00Z"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if old, err := Read(d, "acme", "hub"); err != nil || old.SessionID != "s-0" || old.RunID != "" {
		t.Errorf("schema 1: %+v %v", old, err)
	}
}
