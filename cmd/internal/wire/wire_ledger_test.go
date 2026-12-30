package wire

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/adapters/dirs"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/app/startconfig"
	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/domain/words"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The binary's ledger refuses a line whose kind is neither skein's nor
// namespaced before it is sent, and sends every one of skein's own kinds and
// a namespaced one.
//
// What it costs when this fails: a misspelt action lands in the ledger, and
// what reads it counts a kind nothing else writes.
func TestTheBinaryChecksLedgerKinds(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	if err := ledger.Append(d, ledger.Line{Project: "acme", Action: "reconciled", Reason: "an unknown kind"}); !errors.Is(err, ledger.ErrKind) {
		t.Errorf("a bare unknown kind: %v, want ErrKind", err)
	}
	// no skein-engine runs here, so a line that passes the check ends there
	for _, k := range append(words.LedgerKinds, words.LedgerKind{Kind: "acme.reconciled"}) {
		if err := ledger.Append(d, ledger.Line{Project: "acme", Action: k.Kind, Reason: "a known kind"}); !errors.Is(err, spec.ErrEngineDown) {
			t.Errorf("%q: %v, want it sent to skein-engine", k.Kind, err)
		}
	}
}

// The binary's ledger is skein-engine's: with none up a read is an error,
// and a runs.jsonl in the state folder is neither read nor written.
//
// What it costs when this fails: an old file answers for the ledger, or a
// command goes on as if nothing had happened when the ledger is unread.
func TestTheBinaryKeepsNoLedgerFile(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	old := filepath.Join(d.State, "runs.jsonl") // the file an older skein kept
	was := []byte(`{"schema":1,"project":"acme","action":"sent","at":"2026-01-02T03:04:05Z"}` + "\n")
	if err := os.WriteFile(old, was, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, _, err := ledger.Read(d, "acme"); !errors.Is(err, spec.ErrEngineDown) || len(got) != 0 {
		t.Errorf("a read with no skein-engine: %d lines, %v, want none and ErrEngineDown", len(got), err)
	}
	if err := ledger.Append(d, ledger.Line{Project: "acme", Action: ledger.Sent}); !errors.Is(err, spec.ErrEngineDown) {
		t.Errorf("a line with no skein-engine: %v, want ErrEngineDown", err)
	}
	if now, err := os.ReadFile(old); err != nil || string(now) != string(was) {
		t.Errorf("runs.jsonl now holds %q (%v), want it left as it was", now, err)
	}
}

// A start and a hook, with the binary's wiring and no skein-engine up,
// read and write none of the files an older skein kept: the hook watches
// the agent's wake file, a change to the old inbox wakes no one with its
// note, and the start's ledger line, run record, held notes and the note
// it tells a parent are the Engine's, each refused while it is down. Every
// old file is as it was, and no file of those names is made anywhere in
// the state folder.
//
// What it costs when this fails: a note from before the move is delivered
// again, or a line lands in a file nothing reads, and is lost.
func TestAStartAndAHookTouchNoOldFile(t *testing.T) {
	// oldFiles are the files an older skein kept in its state folder, by where
	// it kept them, each with a line it would have read: the ledger, the chain
	// heads' log, an agent's inbox holding a note, the run log, an agent's
	// binding and its last launch, the fleet's holds, an instance's record,
	// the fleets the Engine owned, and the config an agent started with and
	// which it started with last, the machine's registry of projects and when a person's up last ran.
	oldFiles := map[string]string{
		"runs.jsonl":                                     `{"schema":1,"project":"acme","agent":"builder-2","action":"sent","at":"2026-01-02T03:04:05Z"}`,
		"anchors/heads.jsonl":                            `{"seq":1,"root":"00"}`,
		"acme/agents/builder-2/inbox.jsonl":              `{"id":"send-0","at":"2026-01-02T03:04:05Z","from":"hub","text":"a note from before"}`,
		"cli-runs.jsonl":                                 `{"run":"r-0","argv":["skein","start"],"code":0}`,
		"acme/agents/builder-2/inbox.jsonl.taken":        "0",
		"acme/agents/builder-2/session.json":             `{"schema":2,"project":"acme","agent":"builder-2","sessionId":"s0","pid":null,"at":"2026-01-02T03:04:05Z"}`,
		"acme/agents/builder-2/launch.json":              `{"session":"s0","at":"2026-01-02T03:04:05Z"}`,
		"acme/stopped.json":                              `{"builder-2":{"by":"hub","at":"2026-01-02T03:04:05Z"}}`,
		"acme/instances/reviewer-1a2b.json":              `{"kind":"reviewer","parent":"hub","at":"2026-01-02T03:04:05Z"}`,
		"engine/fleets.json":                             `{"acme":{"file":"/acme/skein.toml"}}`,
		"acme/agents/builder-2/config/aaaaaaaaaaa1.json": `{"project":"acme","agent":"builder-2","hash":"aaaaaaaaaaa1"}`,
		"acme/agents/builder-2/config/started":           "aaaaaaaaaaa1",
		"projects.toml":                                  "[acme]\nfile = \"/acme/skein.toml\"",
		"engine/last-up":                                 "2026-01-02T03:04:05Z",
	}
	d := ownFolders(t) // the hook's too: the old files are where it would look
	state := d.State
	for rel, line := range oldFiles {
		p := filepath.Join(state, rel)
		if err := errors.Join(os.MkdirAll(filepath.Dir(p), 0o700), os.WriteFile(p, []byte(line+"\n"), 0o600)); err != nil {
			t.Fatal(err)
		}
	}

	// the hook, as Claude runs it for builder-2's session
	t.Setenv("SKEIN_PROJECT", "acme")
	t.Setenv("SKEIN_AGENT", "builder-2")
	t.Setenv("CLAUDE_PID", "")
	hook := func(event, payload string) (int, string) {
		t.Helper()
		io := isolate.TempDir(t)
		in, out := filepath.Join(io, "in"), filepath.Join(io, "out")
		if err := os.WriteFile(in, []byte(payload), 0o600); err != nil {
			t.Fatal(err)
		}
		fin, err := os.Open(in)
		if err != nil {
			t.Fatal(err)
		}
		fout, err := os.Create(out)
		if err != nil {
			t.Fatal(err)
		}
		stdin, stdout, stderr := os.Stdin, os.Stdout, os.Stderr //nolint:forbidigo // as below
		os.Stdin, os.Stdout, os.Stderr = fin, fout, fout        //nolint:forbidigo // the hook reads and answers on the process's own streams, as Claude hands them
		code := cmd.Hook("claude", event, "")
		os.Stdin, os.Stdout, os.Stderr = stdin, stdout, stderr //nolint:forbidigo // put back
		_, _ = fin.Close(), fout.Close()
		b, _ := os.ReadFile(out)
		return code, strings.ReplaceAll(string(b), `\\`, `\`) // the answer is JSON, which doubles a Windows path's separators
	}
	old := filepath.Join(state, "acme", "agents", "builder-2", "inbox.jsonl")
	if _, said := hook("SessionStart", `{"session_id":"s1","source":"startup"}`); strings.Contains(said, "inbox.jsonl") || !strings.Contains(said, filepath.Join("builder-2", "wake")) {
		t.Errorf("the session start watches otherwise than the wake file:\n%s", said)
	}
	if code, said := hook("FileChanged", `{"session_id":"s1","hook_event_name":"FileChanged","file_path":"`+old+`","event":"change"}`); code == 2 || strings.Contains(said, "a note from before") {
		t.Errorf("a change to the old inbox woke the session: exit %d:\n%s", code, said)
	}

	// the start: its config, its ledger line, its run record, the notes it
	// carries, and the note it tells its parent
	startsConfigWithNoEngine(t, d)
	if err := ledger.Append(d, ledger.Line{Project: "acme", Agent: "builder-2", Action: ledger.Started, Reason: "declared and not running"}); !errors.Is(err, spec.ErrEngineDown) {
		t.Errorf("the start's ledger line: %v, want ErrEngineDown", err)
	}
	if got, _, err := ledger.Read(d, "acme"); err == nil || len(got) != 0 {
		t.Errorf("the ledger read %d lines, %v, want none and an error", len(got), err)
	}
	if rec, err := spec.WiredRunRecords(state); err != nil {
		t.Errorf("the run records: %v", err)
	} else if r, err := rec.Begin([]string{"skein", "start", "builder-2", "--apply"}); err == nil {
		r.Set("agent", "builder-2")
		_ = r.Finish(0, "started", "builder-2")
	}
	if notes, _, err := inbox.HeldPast(d, "acme", "builder-2", 0); err == nil || len(notes) != 0 {
		t.Errorf("the start's held notes: %+v, %v, want none and an error", notes, err)
	}
	if n, err := lifecycle.Held(d, "acme", "builder-2"); err == nil || n != 0 {
		t.Errorf("the notes held for the start: %d, %v, want an error", n, err)
	}
	if in, err := spec.WiredInbox(); err != nil {
		t.Errorf("the inbox: %v", err)
	} else if err := in.Post(t.Context(), state, "acme", "hub", spec.InboxNote{At: time.Now(), From: "builder-2", Text: "builder-2 started"}); err == nil {
		t.Error("the note to the parent was held with no skein-engine up")
	}

	for rel, line := range oldFiles {
		if b, err := os.ReadFile(filepath.Join(state, rel)); err != nil || string(b) != line+"\n" {
			t.Errorf("%s now holds %q (%v), want it as it was", rel, b, err)
		}
	}
	names := map[string]bool{}
	for rel := range oldFiles {
		names[filepath.Base(rel)] = true
	}
	_ = filepath.WalkDir(state, func(p string, e fs.DirEntry, err error) error {
		rel, _ := filepath.Rel(state, p)
		if err == nil && !e.IsDir() && names[e.Name()] && oldFiles[filepath.ToSlash(rel)] == "" {
			t.Errorf("%s was made", rel)
		}
		return nil
	})
}

// ownFolders is skein's folders in a home of the test's own, which the test's
// process has as its environment until the test ends.
func ownFolders(t *testing.T) paths.Dirs {
	t.Helper()
	for _, kv := range testkit.ChildEnv(t).Environ() {
		name, value, _ := strings.Cut(kv, "=")
		t.Setenv(name, value)
	}
	d, err := dirs.ReadHere(os.Getenv)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// startsConfigWithNoEngine is a start's config kept with no skein-engine
// up, refused, and the config builder-2 started with read as none, since no
// Engine ever kept one, never the old config folder's.
func startsConfigWithNoEngine(t *testing.T, d paths.Dirs) {
	t.Helper()
	if err := startconfig.Record(t.Context(), d, roster.Effective{Project: "acme", Agent: "builder-2", Hash: "bbbbbbbbbbb2"}); !errors.Is(err, spec.ErrEngineDown) {
		t.Errorf("the start's config: %v, want ErrEngineDown", err)
	}
	if e, err := startconfig.Started(t.Context(), d, "acme", "builder-2"); !errors.Is(err, startconfig.ErrNotStarted) {
		t.Errorf("the config builder-2 started with: %s, %v, want none, since no Engine ever kept one", e.Hash, err)
	}
}
