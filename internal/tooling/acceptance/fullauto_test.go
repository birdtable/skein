package acceptance

import (
	"context"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/domain/brief"
	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// fullAutoWaiting is the file that lists the parts of the full-auto case still waiting on the
// change that makes them hold, one "part: what it waits on" a line.
const fullAutoWaiting = "testdata/full-auto/waiting.txt"

// fullAutoMostWaiting is the most lines fullAutoWaiting may hold: it only falls, as each part's
// change lands and its waiting call goes.
const fullAutoMostWaiting = 14

// waitingOn skips the rest of a full-auto part, naming what it waits on. Every call is a line of
// fullAutoWaiting, word for word, so a part is never skipped silently.
func waitingOn(t *testing.T, part, row string) {
	t.Helper()
	t.Skipf("waiting on %s (%s)", row, part) //nolint:forbidigo // tests.admission.5: every call is a line of testdata/full-auto/waiting.txt, which only falls
}

// A fleet in a full-auto state, through the real binary and the fakes alone: nothing reaches a
// person. A question from every rung of the chain is refused and sent up it; the folder a start
// makes is trusted before the session opens, so no dialog stands in front of the brief; a
// stalled agent, a queued note and a notice end without a person; and over weeks, a stalled
// heavy job, a spent budget, a filling context and the store's growth each end without one too,
// each as its waiting line says until the change that makes it hold lands.
//
// What it costs when this fails: a fleet left to run overnight stops at a question, a dialog or
// a stall that waits for a person who is asleep, and the night's work is lost.
func TestAFullAutoFleetReachesNoPerson(t *testing.T) {
	t.Parallel()
	t.Run("questions", fullAutoQuestions)
	t.Run("dialogs", fullAutoDialogs)
	t.Run("stall", func(t *testing.T) {
		t.Parallel()
		waitingOn(t, "stall", "the Orchestrator's sweep, which restarts a stalled agent or names it to its lead")
	})
	t.Run("send", func(t *testing.T) {
		t.Parallel()
		waitingOn(t, "send", "send delivering a queued note with no second command")
	})
	t.Run("notices", func(t *testing.T) {
		t.Parallel()
		waitingOn(t, "notices", "the notice exceptions, so only a configured exception reaches a person")
	})
	// the long run: weeks unattended, each part a change that lets the fleet run that long alone
	t.Run("heavy slot", func(t *testing.T) {
		t.Parallel()
		waitingOn(t, "heavy slot", "a heavy-slot holder gone quiet shown as stalled and named to its lead")
	})
	t.Run("budget", func(t *testing.T) {
		t.Parallel()
		waitingOn(t, "budget", "the lead told once, through its inbox, at 80% of an item's budget")
	})
	t.Run("repeat notice", func(t *testing.T) {
		t.Parallel()
		waitingOn(t, "repeat notice", "a notice sent once per episode, never again while the agent works")
	})
	t.Run("context", func(t *testing.T) {
		t.Parallel()
		waitingOn(t, "context", "a lead warned before an agent's context reaches its limit")
	})
	t.Run("quiet", fullAutoQuiet)
	t.Run("engine hang", func(t *testing.T) {
		t.Parallel()
		waitingOn(t, "engine hang", "a hung round or door ending the Engine, so its unit starts it again")
	})
	t.Run("restart bound", func(t *testing.T) {
		t.Parallel()
		waitingOn(t, "restart bound", "restarts bound by a growing gap, then the agent held and its lead told once")
	})
	t.Run("limit", func(t *testing.T) {
		t.Parallel()
		waitingOn(t, "limit", "an account's limit shown as limit until its reset, and a failed turn continued a bounded number of times, then sent to the lead")
	})
	t.Run("prune", func(t *testing.T) {
		t.Parallel()
		waitingOn(t, "prune", "the Engine pruning every day, and when a start or a job waits on the disk floor")
	})
	t.Run("store", func(t *testing.T) {
		t.Parallel()
		waitingOn(t, "store", "the store keeping rows and files only for machine.toml's keep_days")
	})
}

// fullAutoQuestions: in a state marked unattended whose ask list is empty, a question from a
// builder, its lead and the hub at the top is refused, each told to send it up the chain.
func fullAutoQuestions(t *testing.T) {
	t.Parallel()
	engine := map[string]string{}
	enginetest.Start(t, isolate.TempDir(t), engine)
	state, fleet := engine["XDG_STATE_HOME"], isolate.TempDir(t)
	roster := "project = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 3\n[phase]\nrepo = \"acme/hq\"\nfile = \"phase.json\"\n" +
		"[states.night]\nunattended = true\n" +
		"[agents]\nhub = { kind = \"lead\", repo = \"acme/hq\" }\n" +
		"lead-1 = { kind = \"lead\", repo = \"acme/hq\", reports_to = \"hub\" }\n" +
		"builder-2 = { kind = \"builder\", repo = \"acme/shop\", reports_to = \"lead-1\" }\n"
	writeFile(t, filepath.Join(fleet, "skein.toml"), roster)
	writeFile(t, filepath.Join(state, "skein", "projects.toml"),
		"[project.acme]\nfile = \""+filepath.Join(fleet, "skein.toml")+"\"\nregistered = 2026-10-21T08:00:00Z\n")
	// the phase as a fetch an instant ago left it, so the guard reads it and fetches nothing
	body := `{"phase":"night","decision":"the operator, for the night"}`
	cache, err := json.Marshal(map[string]any{"at": time.Now().UTC(), "body": json.RawMessage(body)})
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(state, "skein", "acme", "cache", "phase.json"), string(cache))
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	opened := spool.Event{TS: time.Now(), Project: "acme", Agent: "hub", Kind: spec.SpoolNotified, Src: "reconcile", V: spool.Version}
	opened.ID = spool.NewID(opened.TS)
	if err := engineclient.AtSocket(filepath.Join(state, "skein")).PutEvent(ctx, opened, nil); err != nil {
		t.Fatalf("a first row: %v", err)
	}
	ask := `{"tool_name":"AskUserQuestion","tool_input":{"questions":[]}}`
	for _, agent := range []string{"builder-2", "lead-1", "hub"} {
		env := map[string]string{"XDG_STATE_HOME": state, "XDG_DATA_HOME": isolate.TempDir(t), "XDG_CONFIG_HOME": engine["XDG_CONFIG_HOME"],
			"XDG_RUNTIME_DIR": engine["XDG_RUNTIME_DIR"], "SKEIN_PROJECT": "acme", "SKEIN_AGENT": agent}
		r := clitest.RunStdin(t, isolate.TempDir(t), env, ask, "hook", "claude", "PreToolUse", "ask")
		if r.Code != 0 || !strings.Contains(r.Stdout, `"permissionDecision":"deny"`) || !strings.Contains(r.Stdout, brief.Unattended) {
			t.Errorf("%s's question: exit %d, want it refused and sent up the chain:\nstdout %q\nstderr %q", agent, r.Code, r.Stdout, r.Stderr)
		}
		if strings.Contains(r.Stdout, "could not be read") {
			t.Errorf("%s's question was refused on an unread phase, not on the unattended state: %q", agent, r.Stdout)
		}
	}
	waitingOn(t, "questions", "the top rung deciding its own question, as the hub has no lead to send it to")
}

// fullAutoDialogs: a start marks the folder it made trusted in Claude's own file before the
// session opens, so the folder-trust dialog never stands between the session and its brief,
// and a start on another account avoids the account dialog or tells its lead
// (fullAutoAccountDialog).
func fullAutoDialogs(t *testing.T) {
	t.Parallel()
	env, run, agents := startMachine(t)
	// Claude's home is the case's own across its runs, so the start's write can be read back
	home := clitest.SignedIn(t, isolate.TempDir(t))
	env["CLAUDE_CONFIG_DIR"] = home
	if r := run("start", "builder", "--apply"); r.Code != 0 {
		t.Fatalf("start builder: exit %d:\n%s", r.Code, r.Out())
	}
	b, err := os.ReadFile(filepath.Join(home, ".claude.json"))
	if err != nil {
		t.Fatalf("the start wrote no Claude file to mark its folder trusted: %v", err)
	}
	var global struct {
		Projects map[string]struct {
			HasTrustDialogAccepted bool `json:"hasTrustDialogAccepted"`
		} `json:"projects"`
	}
	if err := json.Unmarshal(b, &global); err != nil {
		t.Fatal(err)
	}
	folder, err := filepath.EvalSymlinks(filepath.Join(agents, "builder"))
	if err != nil {
		t.Fatal(err)
	}
	if !global.Projects[folder].HasTrustDialogAccepted && !global.Projects[filepath.Join(agents, "builder")].HasTrustDialogAccepted {
		t.Errorf("the start left builder's folder %s untrusted, so the trust dialog opens:\n%s", folder, b)
	}
	t.Run("account", fullAutoAccountDialog)
}

// writeFile writes body to path, its folders made.
func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// The full-auto case's waiting parts are the lines of its list, word for word, and the list only
// falls: a part waits only where the list says so, and a line no call makes any more is gone.
//
// What it costs when this fails: a part of the case is skipped and nobody sees it, or a part
// that now holds is still listed as waiting.
func TestTheFullAutoCaseListsEveryPartStillWaiting(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile(fullAutoWaiting)
	if err != nil {
		t.Fatal(err)
	}
	var listed []string
	for l := range strings.Lines(string(b)) {
		if l = strings.TrimSpace(l); l != "" {
			listed = append(listed, l)
		}
	}
	f, err := parser.ParseFile(token.NewFileSet(), "fullauto_test.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var called []string
	ast.Inspect(f, func(n ast.Node) bool {
		c, ok := n.(*ast.CallExpr)
		if fn, named := callee(c, ok); !named || fn != "waitingOn" || len(c.Args) != 3 {
			return true
		}
		part, row := plainString(c.Args[1]), plainString(c.Args[2])
		if part == "" || row == "" {
			t.Errorf("a waitingOn call names its part or row in other than a plain string")
		}
		called = append(called, part+": "+row)
		return true
	})
	slices.Sort(listed)
	slices.Sort(called)
	if !slices.Equal(listed, called) {
		t.Errorf("%s lists\n  %s\nand the case waits on\n  %s", fullAutoWaiting, strings.Join(listed, "\n  "), strings.Join(called, "\n  "))
	}
	if len(listed) > fullAutoMostWaiting {
		t.Errorf("%s holds %d waiting parts, more than its %d: the list only falls", fullAutoWaiting, len(listed), fullAutoMostWaiting)
	}
}

// callee is the name c calls, when c is a call (ok) of a plain name.
func callee(c *ast.CallExpr, ok bool) (string, bool) {
	if !ok {
		return "", false
	}
	id, named := c.Fun.(*ast.Ident)
	if !named {
		return "", false
	}
	return id.Name, true
}

// plainString is e's value when e is a string literal, else "".
func plainString(e ast.Expr) string {
	lit, ok := e.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return ""
	}
	v, err := strconv.Unquote(lit.Value)
	if err != nil {
		return ""
	}
	return v
}
