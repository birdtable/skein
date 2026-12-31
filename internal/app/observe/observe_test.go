package observe_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/proc"
	runclaude "github.com/birdtable/skein/internal/adapters/runtime/claude"
	"github.com/birdtable/skein/internal/adapters/runtime/claude/transcript"
	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/app/observe"
	observed "github.com/birdtable/skein/internal/app/observe/contract"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/readtest"
	"github.com/birdtable/skein/internal/view/read"
)

// The agent each situation is about: acme's on-demand builder, which the
// made-up machine holds no record, binding or transcript of.
const (
	subject = "builder-3"
	session = "55555555-5555-4555-8555-555555555555"
	livePID = 4400
	deadPID = 4999
	// otherPID is a second running process of the subject's.
	otherPID = 4401
	started  = "Wed Oct 21 11:30:00 2026"
)

// folder is the subject's worktree, as acme's roster places it.
var folder = readtest.Folder(subject) //nolint:gochecknoglobals // a fixed value the tests read

// The view reads transcripts and record files through what the binary
// wires (cmd/internal/wire/wire_transcript.go, wire_claude.go).
func init() { //nolint:gochecknoinits // registry: wired once, as cmd/skein wires it
	spec.RegisterTranscripts(transcript.Reader{})
	spec.RegisterSessionFiles(runclaude.SessionFiles{})
}

// statusDrift is status's side of observed.Drift, as internal/cli/cmd sets
// it; that package's own same-answer test runs the command.
var statusDrift = observed.Drift{AdoptedDown: true} //nolint:gochecknoglobals // a fixed value the tests read

type answer struct {
	state contract.State
	why   string
}

// noStart is the view's reason where the ledger says nothing of a session.
const noStart = "the fleet's history holds no start of it, so whether it stood down cleanly is not known"

// A situation is what the machine holds of the subject.
type situation struct {
	name string
	// files are session records by file name, written as they are.
	files map[string]string
	// pid and source make a binding, none for pid 0.
	pid    int
	source string
	// ledger is the actions the run ledger holds, in order.
	ledger []string
	// pin names the Drift field the two answers differ by, "" for none.
	pin          string
	status, view answer
}

func record(pid int, status string) string {
	return fmt.Sprintf(`{"pid":%d,"procStart":%q,"sessionId":%q,"cwd":%q,"name":%q,"status":%q,"startedAt":1792580000000,"statusUpdatedAt":1792586880000,"version":"2.1.304","kind":"interactive"}`,
		pid, started, session, folder, subject, status)
}

// TestStatusAndTheViewAgree holds status's and the view's state and reason
// for each situation an agent can be in, both as they are today. Where
// they differ the row names the observed.Drift field that makes them, so
// settling one turns its row to one answer. A row with no pin must give
// one answer.
//
// What it costs when this fails: status and the page say different things
// of one agent and nothing records that anyone chose it.
func TestStatusAndTheViewAgree(t *testing.T) { //nolint:paralleltest // serial: left as main has it, its cases share what init wires
	for _, s := range []situation{ //nolint:paralleltest // serial: as its test
		{name: "live",
			files: map[string]string{"4400.json": record(livePID, "busy")}, ledger: []string{ledger.Started},
			status: answer{contract.Working, ""}, view: answer{contract.Working, ""}},
		{name: "idle",
			files: map[string]string{"4400.json": record(livePID, "idle")}, ledger: []string{ledger.Started},
			status: answer{contract.Idle, ""}, view: answer{contract.Idle, ""}},
		{name: "dead record",
			files:  map[string]string{"4999.json": record(deadPID, "busy")},
			status: answer{contract.Unknown, "its last session has ended, and " + noStart},
			view:   answer{contract.Unknown, "its last session has ended, and " + noStart}},
		{name: "dead record, its run ended clean", // B-616
			files: map[string]string{"4999.json": record(deadPID, "busy")}, ledger: []string{ledger.Started, ledger.Closed},
			status: answer{contract.Exited, ""}, view: answer{contract.Exited, ""}},
		{name: "dead record, its run never closed",
			files: map[string]string{"4999.json": record(deadPID, "busy")}, ledger: []string{ledger.Started},
			status: answer{contract.StoppedUnexpectedly, ""}, view: answer{contract.StoppedUnexpectedly, ""}},
		{name: "bound with no record, running",
			pid:    livePID,
			status: answer{contract.Unknown, "no session record was read, and its bound session 55555555 may still run as pid 4400"},
			view:   answer{contract.Unknown, "no session record was read, and its bound session 55555555 may still run as pid 4400"}},
		{name: "bound with no record, running, its last run ended clean", // the ledger's last word is not the running session's (B-614)
			pid: livePID, ledger: []string{ledger.Started, ledger.Closed},
			status: answer{contract.Unknown, "no session record was read, and its bound session 55555555 may still run as pid 4400"},
			view:   answer{contract.Unknown, "no session record was read, and its bound session 55555555 may still run as pid 4400"}},
		{name: "bound with no record, gone",
			pid:    deadPID, // B-617
			status: answer{contract.Unknown, "no live session, and " + noStart},
			view:   answer{contract.Unknown, "no live session, and " + noStart}},
		{name: "no record",
			status: answer{contract.NotStarted, ""}, view: answer{contract.NotStarted, ""}},
		{name: "adopted down",
			pid: deadPID, source: bound.SourceAdopt, ledger: []string{ledger.Adopted}, pin: "AdoptedDown",
			status: answer{contract.Exited, ""},
			view:   answer{contract.StoppedUnexpectedly, ""}},
		{name: "several records",
			files:  map[string]string{"4400.json": record(livePID, "busy"), "4401.json": record(otherPID, "idle")},
			status: answer{contract.Unknown, "2 sessions match this agent"}, view: answer{contract.Unknown, "2 sessions match this agent"}},
		{name: "unreadable record",
			files:  map[string]string{"4400.json": "not a record"},
			status: answer{contract.Unknown, "1 session record here could not be read, and may be this agent's"},
			view:   answer{contract.Unknown, "1 session record here could not be read, and may be this agent's"}},
	} {
		t.Run(s.name, func(t *testing.T) {
			cfg := readtest.Config(t)
			d := paths.Dirs{State: cfg.Dirs.State}
			sessions := filepath.Join(cfg.ClaudeDir, "sessions")
			for name, body := range s.files {
				if err := os.WriteFile(filepath.Join(sessions, name), []byte(body), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			table := readtest.Table()
			for _, pid := range []int{livePID, otherPID} {
				table[pid] = proc.Proc{PID: pid, PPID: 1, Name: "claude", Start: started}
			}
			cfg.Procs = func() (proc.Table, error) { return table, nil }
			if s.pid != 0 {
				pid := s.pid
				if err := bound.Write(t.Context(), d, bound.Binding{Schema: 1, Project: "acme", Agent: subject, SessionID: session, Cwd: folder, PID: &pid, PIDStart: started, Source: s.source}); err != nil {
					t.Fatal(err)
				}
			}
			for i, action := range s.ledger {
				l := ledger.Line{Schema: 1, At: readtest.Now.Add(time.Duration(i-60) * time.Minute), Project: "acme", Agent: subject, Action: action, Reason: "made up"}
				if err := ledger.Append(d, l); err != nil {
					t.Fatal(err)
				}
			}
			alive := func(pid int, start string) spec.Tri {
				if table.Alive(pid, start) {
					return spec.Yes
				}
				return spec.No
			}
			status := statusSays(t, d, sessions, alive)
			view := viewSays(t, cfg)
			if status != s.status {
				t.Errorf("status says %+v, held as %+v", status, s.status)
			}
			if view != s.view {
				t.Errorf("the view says %+v, held as %+v", view, s.view)
			}
			if (s.pin == "") != (s.status == s.view) {
				t.Errorf("held as %+v and %+v with the pin %q: a pin names the Drift field of answers that differ, and only of those", s.status, s.view, s.pin)
			}
		})
	}
}

// statusSays gathers the subject as status's report does and derives it
// with status's drift.
func statusSays(t *testing.T, d paths.Dirs, sessions string, alive spec.Liveness) answer {
	t.Helper()
	reads, err := runclaude.Records{Dir: sessions}.Sessions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	cands, unbound := observe.Candidates(t.Context(), bound.Read, d, "acme", []observed.Member{{Name: subject, Dir: folder}})
	lines, _, ledgerErr := ledger.Read(d, "acme")
	p := observe.Match(reads, cands).Living(func(rd spec.SessionRead) spec.Tri { return observe.Alive(rd, alive) })
	mine := p.Found[subject]
	in := observed.Agent{Binding: cands[0].Binding, BindingErr: unbound[subject], Records: mine, LedgerRead: ledgerErr == nil}
	if in.LedgerRead {
		in.Ran, in.Clean = ledger.Ended(lines, subject)
	}
	if len(mine) == 1 {
		in.Alive = observe.Alive(mine[0], alive)
	}
	ans := observe.Derive(in, p, alive, statusDrift)
	return answer{ans.State, ans.Why}
}

// viewSays is the subject's state and reason in the view's live snapshot.
func viewSays(t *testing.T, cfg read.Config) answer {
	t.Helper()
	s, err := read.New(cfg).Snapshot(context.Background(), "acme", time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range s.Agents {
		if a.Name == subject {
			return answer{contract.State(a.State), a.Why}
		}
	}
	t.Fatalf("the view's snapshot has no %s", subject)
	return answer{}
}
