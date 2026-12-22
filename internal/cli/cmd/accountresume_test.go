package cmd

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/runtime/claude"
	"github.com/birdtable/skein/internal/adapters/runtime/claude/transcript"
	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A start on another account is the one the plan says: a session bound in the
// default home, then started again. A move a person chose, by --account or an
// account pinned in the roster, resumes by id where the work home holds the
// transcript and by the binding's own path where it does not. A move skein
// makes on its own, with the account auto or unset, is fresh unless
// account_resume is set, and --fresh beats either.
//
// What it costs when this fails: the plan says "resumes" and claude cannot
// find the id in the new home, or a conversation crosses accounts unasked, or
// a person's pinned move loses its conversation.
func TestAStartOnAnotherAccountFollowsTheAccountRule(t *testing.T) {
	for _, c := range []struct {
		name   string
		moved  movedOpts
		linked bool // the work home holds the transcript too
		fresh  bool
		path   bool // --resume names the binding's path, not the id
		words  string
	}{
		{"row 4: an auto move, not turned on", movedOpts{bound: "work"}, false, true, false, "fresh: moves from work to default on its own"},
		{"row 5: an auto move, account_resume on", movedOpts{bound: "work", on: true}, false, false, false, ""},
		{"row 5: pinned in the roster, the new home holds it", movedOpts{pin: "work"}, true, false, false, ""},
		{"row 5: pinned in the roster, only the binding's path holds it", movedOpts{pin: "work"}, false, false, true, ""},
		{"row 5: --account, the new home holds it", movedOpts{account: "work"}, true, false, false, ""},
		{"row 5: --account, only the binding's path holds it", movedOpts{account: "work"}, false, false, true, ""},
		{"row 4: --account auto is cswap's move", movedOpts{bound: "work", account: "auto"}, false, true, false, "fresh: moves from work to default on its own"},
		{"row 1: a person's move with --fresh", movedOpts{pin: "work", fresh: true}, true, true, false, "fresh: asked for with --fresh"},
	} {
		t.Run(c.name, func(t *testing.T) {
			argv, out, old, id := movedStart(t, c.moved, c.linked)
			i := slices.Index(argv, "--resume")
			switch {
			case c.fresh:
				if i >= 0 || !strings.Contains(out, c.words) {
					t.Errorf("a fresh start resumes or the plan is silent: %v\n%s", argv, out)
				}
			case i < 0:
				t.Errorf("no --resume: %v", argv)
			case c.path && argv[i+1] != old:
				t.Errorf("--resume %s, want the binding's path %s", argv[i+1], old)
			case !c.path && argv[i+1] != id:
				t.Errorf("--resume %s, want the id %s", argv[i+1], id)
			}
		})
	}
}

// movedOpts is how a second start differs from the first: the home the
// binding names ("" for default), the roster's account, account_resume, the
// command's --account and --fresh.
type movedOpts struct {
	bound, pin, account string
	on, fresh           bool
}

// movedStart starts builder on the default home, binds it, and starts it
// again as m says: the second start's argv and plan, the binding's
// transcript and the session id.
func movedStart(t *testing.T, m movedOpts, linked bool) (argv []string, out, old, id string) {
	t.Helper()
	flag, pin := "", ""
	if m.on {
		flag = "account_resume = true\n"
	}
	if m.pin != "" {
		pin = "account = \"" + m.pin + "\"\n"
	}
	was := m.bound
	if was == "" {
		was = "default"
	}
	p := newProject(t, `project = "acme"
skein = "0.1"
launcher = "tmux"
cap = 2

[defaults]
`+pin+flag+`
[agents]
builder = { kind = "builder", repo = "me/acme" }
`)
	work := t.TempDir()
	machine := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "skein", "machine.toml")
	writeFile(t, machine, "[accounts]\nhomes = [{ label = \"work\", dir = \""+work+"\" }]\n")
	wt := p.worktree(t, "builder")
	dryRun(t, false)
	if o, code := capture(t, func() int { return Start(StartOptions{File: p.file, Name: "builder"}) }); code != 0 {
		t.Fatalf("first start: exit %d\n%s", code, o)
	}
	id, err := readLaunched(envDirs(t), "acme", "builder")
	if err != nil || id == "" {
		t.Fatalf("launched %q: %v", id, err)
	}
	old = transcript.Path(p.claude, wt, id)
	writeFile(t, old, "{}\n")
	if linked {
		writeFile(t, transcript.Path(work, wt, id), "{}\n")
	}
	if err := bound.Write(t.Context(), envDirs(t), state.Binding{Schema: bound.Schema, Project: "acme", Agent: "builder", SessionID: id,
		Transcript: old, Source: "startup", Home: was, At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	hs, _ := p.fake.List(context.Background(), "acme")
	for _, h := range hs {
		_ = p.fake.Close(context.Background(), h, time.Second) //nolint:errcheck // the fake
	}
	out, code := capture(t, func() int {
		return Start(StartOptions{File: p.file, Name: "builder", Account: m.account, Fresh: m.fresh})
	})
	if code != 0 {
		t.Fatalf("second start: exit %d\n%s", code, out)
	}
	return p.fake.Started["builder"].Argv, out, old, id
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// A session the switcher's other account wrote, in the same home, starts
// fresh with its brief: the binding's account reaches the plan, and the start
// names both accounts and passes no --resume, where Claude would ask whether
// to resume another account's session (account_dialog's default).
//
// What it costs when this fails: the agent resumes into "This session belongs
// to another account" and sits there, between its session and its brief.
func TestAStartOnTheSwitchersOtherAccountStartsFresh(t *testing.T) {
	now := time.Now()
	t.Setenv("SKEIN_CSWAP_DIR", switcherAt(t, now, now.Add(5*24*time.Hour), 20))
	p := newProject(t, "project = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 2\n\n[agents]\nbuilder = { kind = \"builder\", repo = \"me/acme\" }\n")
	wt := p.worktree(t, "builder")
	dryRun(t, false)
	if o, code := capture(t, func() int { return Start(StartOptions{File: p.file, Name: "builder"}) }); code != 0 {
		t.Fatalf("first start: exit %d\n%s", code, o)
	}
	id, err := readLaunched(envDirs(t), "acme", "builder")
	if err != nil || id == "" {
		t.Fatalf("launched %q: %v", id, err)
	}
	tx := transcript.Path(p.claude, wt, id)
	writeFile(t, tx, "{}\n")
	if err := bound.Write(t.Context(), envDirs(t), state.Binding{Schema: bound.Schema, Project: "acme", Agent: "builder", SessionID: id,
		Transcript: tx, Source: "startup", Home: "default", Account: "acme-gone", At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	hs, _ := p.fake.List(context.Background(), "acme")
	for _, h := range hs {
		_ = p.fake.Close(context.Background(), h, time.Second)
	}
	out, code := capture(t, func() int { return Start(StartOptions{File: p.file, Name: "builder"}) })
	if code != 0 {
		t.Fatalf("second start: exit %d\n%s", code, out)
	}
	if argv := p.fake.Started["builder"].Argv; slices.Contains(argv, "--resume") || !strings.Contains(out, "fresh: its session ran on account acme-gone and this start runs on ") {
		t.Errorf("resumes into the other account's session, or the plan does not say why: %v\n%s", argv, out)
	}
}

// The same session, with account_dialog = resume, resumes past Claude's
// dialog by its own switch on the resume, and with account_dialog = report
// resumes into it, and the agent's lead is told through its inbox as the
// session opens.
//
// What it costs when this fails: the agent sits at "This session belongs to
// another account" before its brief, and no one hears of it but a person who
// reads its screen.
func TestAStartOnTheSwitchersOtherAccountResumesPastTheDialogOrTellsItsLead(t *testing.T) {
	for _, dialog := range []string{"resume", "report"} {
		t.Run(dialog, func(t *testing.T) {
			now := time.Now()
			t.Setenv("SKEIN_CSWAP_DIR", switcherAt(t, now, now.Add(5*24*time.Hour), 20))
			p := newProject(t, "project = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 2\n\n[defaults]\naccount_dialog = \""+dialog+"\"\n\n[agents]\n"+
				"hub = { kind = \"lead\", repo = \"me/acme\" }\nbuilder = { kind = \"builder\", reports_to = \"hub\", repo = \"me/acme\" }\n")
			wt := p.worktree(t, "builder")
			dryRun(t, false)
			if o, code := capture(t, func() int { return Start(StartOptions{File: p.file, Name: "builder"}) }); code != 0 {
				t.Fatalf("first start: exit %d\n%s", code, o)
			}
			id, err := readLaunched(envDirs(t), "acme", "builder")
			if err != nil || id == "" {
				t.Fatalf("launched %q: %v", id, err)
			}
			tx := transcript.Path(p.claude, wt, id)
			writeFile(t, tx, "{}\n")
			if err := bound.Write(t.Context(), envDirs(t), state.Binding{Schema: bound.Schema, Project: "acme", Agent: "builder", SessionID: id,
				Transcript: tx, Source: "startup", Home: "default", Account: "acme-gone", At: time.Now()}); err != nil {
				t.Fatal(err)
			}
			hs, _ := p.fake.List(context.Background(), "acme")
			for _, h := range hs {
				_ = p.fake.Close(context.Background(), h, time.Second)
			}
			// the lead's inbox, for what the start tells it
			in := &leadInbox{}
			t.Cleanup(spec.RegisterInbox(in))
			out, code := capture(t, func() int { return Start(StartOptions{File: p.file, Name: "builder"}) })
			if code != 0 {
				t.Fatalf("second start: exit %d\n%s", code, out)
			}
			started := p.fake.Started["builder"]
			told, err := len(in.notes), error(nil)
			switch {
			case !slices.Contains(started.Argv, "--resume") || !strings.Contains(out, "(account_dialog = "+dialog+")"):
				t.Errorf("did not resume the other account's session, or the plan does not say why: %v\n%s", started.Argv, out)
			case dialog == "resume" && (started.Env[claude.AccountDialogVar] != "1" || told != 0):
				t.Errorf("a resume past the dialog: env %v, hub told %d (%v)", started.Env, told, err)
			case dialog == "report" && (started.Env[claude.AccountDialogVar] != "" || told != 1):
				t.Errorf("a resume into the dialog: env %v, hub told %d (%v)", started.Env, told, err)
			case dialog == "report" && (in.to[0] != "hub" || !strings.Contains(in.notes[0].Text, "builder (kind builder) was resumed into the runtime's dialog asking whether to resume account acme-gone's session")):
				t.Errorf("the lead's note: %v %+v", in.to, in.notes)
			}
		})
	}
}

// leadInbox is an inbox that keeps what is posted to it, and holds nothing.
type leadInbox struct {
	to    []string
	notes []spec.InboxNote
}

func (l *leadInbox) Post(_ context.Context, _, _, agent string, n spec.InboxNote) error {
	l.to, l.notes = append(l.to, agent), append(l.notes, n)
	return nil
}

func (*leadInbox) Pending(string, string, string) (int, error) { return 0, nil }

func (*leadInbox) Waiting(string, string, string) ([]spec.InboxNote, error) { return nil, nil }
