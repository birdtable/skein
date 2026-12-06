package lifecycle_test

import (
	"os"
	"path/filepath"
	"testing"

	runclaude "github.com/birdtable/skein/internal/adapters/runtime/claude"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

const (
	pocID = "0a1b2c3d-5101-4111-8111-111111111111"
	hubID = "0a1b2c3d-5201-4111-8111-111111111111"
)

// records is a config home's sessions folder, each file a record as Claude
// writes it: poc's session, run twice and exited (its second process the
// later), hub's, which still runs, and a record that does not read.
func records(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(isolate.TempDir(t), "sessions")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"5101.json": `{"pid":5101,"procStart":"Sun Dec  6 05:00:00 2026","sessionId":"` + pocID + `","cwd":"/acme-home/agents/poc","name":"poc","status":"idle","startedAt":1796533200000,"statusUpdatedAt":1796533300000,"kind":"interactive"}`,
		"5102.json": `{"pid":5102,"procStart":"Sun Dec  6 05:30:00 2026","sessionId":"` + pocID + `","cwd":"/acme-home/agents/poc","name":"poc","status":"busy","startedAt":1796535000000,"statusUpdatedAt":1796535100000,"kind":"interactive"}`,
		"5201.json": `{"pid":5201,"procStart":"Sun Dec  6 04:00:00 2026","sessionId":"` + hubID + `","cwd":"/acme-home/agents/hub","name":"hub","status":"busy","startedAt":1796529600000,"statusUpdatedAt":1796535100000,"kind":"interactive"}`,
		"5301.json": `{"pid":5301,"sessionId":`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// G-119: adopt finds an interactive session that has exited in the
// session records, which the runtime reads, though claude agents --json no
// longer lists it: by its name or its id, once per session, the record
// written last, named exited. A session the list holds, or a record that
// does not read, is not offered from the records.
//
// What it costs when this fails: a POC that ended can't join the roster
// with its conversation, though the conversation is on disk; or a live
// session is offered as exited and bound without its process.
func TestAdoptExited(t *testing.T) {
	t.Parallel()
	recs, err := runclaude.SessionFiles{}.Records(t.Context(), records(t))
	if err != nil {
		t.Fatal(err)
	}
	live := []spec.SessionRead{{Source: spec.SourceList, Record: spec.Session{PID: 5201, SessionID: hubID, Cwd: "/acme-home/agents/hub", Name: "hub", Status: spec.StatusBusy}}}
	for _, key := range []string{"poc", pocID} {
		got := lifecycle.Exited(live, recs, key)
		if len(got) != 1 {
			t.Fatalf("adopt %s: %d sessions from the records, want poc's one: %+v", key, len(got), got)
		}
		r := got[0]
		if r.Record.SessionID != pocID || r.Record.Cwd != "/acme-home/agents/poc" || r.Record.StatusUpdatedAt != 1796535100000 || r.Record.PID != 0 {
			t.Errorf("adopt %s found %+v, want poc's session as its later process wrote it, with no pid", key, r.Record)
		}
		if r.Record.Status != lifecycle.StatusExited || r.Source != spec.SourceRecord {
			t.Errorf("adopt %s: status %q from %q, want %q from the record", key, r.Record.Status, r.Source, lifecycle.StatusExited)
		}
	}
	if got := lifecycle.Exited(live, recs, "hub"); len(got) != 0 {
		t.Errorf("a session the list holds was offered as exited: %+v", got)
	}
	if got := lifecycle.Exited(live, recs, "builder-2"); len(got) != 0 {
		t.Errorf("a name no record holds: %+v", got)
	}
}
