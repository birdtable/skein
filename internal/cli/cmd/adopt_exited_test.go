package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/kernel/ending"
)

// G-119: adopt finds an interactive session that has exited, which
// claude agents --json no longer lists, in its home's session records:
// the dry run says it has exited and binds nothing, the apply binds the
// agent to its session and folder with no pid, since its process is gone,
// and a second adopt of it as another agent is refused as the first's.
//
// What it costs when this fails: a POC that ended can't join the roster
// with its conversation, though the record and the conversation are on
// disk; or an exited session is bound to a pid a later process may take.
func TestAdoptBindsAnExitedSessionFromItsRecord(t *testing.T) { //nolint:paralleltest // serial: it swaps con.DryRun(), and homes sets the environment
	roster, home, _ := homes(t, map[string]string{"spike": "<out>"}, nil)
	dir := filepath.Join(home, "agents", "poc")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	const id = "0a1b2c3d-5101-4111-8111-111111111111"
	rec := filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "sessions", "5101.json")
	if err := os.MkdirAll(filepath.Dir(rec), 0o700); err != nil {
		t.Fatal(err)
	}
	body := `{"pid":5101,"procStart":"Sun Dec  6 05:00:00 2026","sessionId":"` + id + `","cwd":"` + dir + `","name":"poc","status":"idle","startedAt":1796533200000,"statusUpdatedAt":1796533300000,"kind":"interactive"}`
	if err := os.WriteFile(rec, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 6, 6, 0, 0, 0, time.UTC)

	dryRun(t, true)
	out, code := capture(t, func() int { return Adopt(AdoptOptions{File: roster, Session: "poc", As: "poc", Now: at}) })
	if code != 0 || !strings.Contains(out, "poc to session "+id) || !strings.Contains(out, "the session has exited") {
		t.Fatalf("a dry run of an exited session: exit %d:\n%s", code, out)
	}
	if _, err := bound.Read(t.Context(), envDirs(t), "tidy", "poc"); err == nil {
		t.Error("a dry run bound")
	}

	con.SetDryRun(false)
	if out, code := capture(t, func() int { return Adopt(AdoptOptions{File: roster, Session: id, As: "poc", Now: at}) }); code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	b, err := bound.Read(t.Context(), envDirs(t), "tidy", "poc")
	if err != nil || b.SessionID != id || b.Cwd != dir || b.PID != nil || b.PIDStart != "" || b.Source != SourceAdopt {
		t.Errorf("poc's binding to its exited session: %+v %v; want its id and folder, no pid", b, err)
	}

	if out, code := capture(t, func() int { return Adopt(AdoptOptions{File: roster, Session: id, As: "poc-2"}) }); code != ending.Code(ending.Usage) || !strings.Contains(out, "is poc's already") {
		t.Errorf("an exited session another agent holds: exit %d:\n%s", code, out)
	}
}
