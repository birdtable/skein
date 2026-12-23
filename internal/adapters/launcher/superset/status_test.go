package superset

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// ranAs is what program said, started through the launcher's agent script in
// a terminal of a Superset whose folder is home, "" for none.
func ranAs(t *testing.T, home, script, program string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	p := exec.CommandContext(ctx, "sh", filepath.ToSlash(script), "sh", "-c", program) //nolint:gosec // the test's own script
	p.Env = append(testkit.Clean(os.Environ()), "SUPERSET_TERMINAL_ID=term-1", "PARADEV_TERMINAL_ID=term-1", "SUPERSET_TAB_ID=tab-1", "SUPERSET_PANE_ID=pane-1")
	if home != "" {
		p.Env = append(p.Env, "SUPERSET_HOME_DIR="+filepath.ToSlash(home), "PARADEV_HOME_DIR="+filepath.ToSlash(home))
	}
	out, err := p.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	return string(out)
}

// supersetHome is a folder as Superset keeps one, whose hook prints what it is
// told, byte for byte (dash's echo reads the backslashes in it), and a superset command beside it that prints the folder it was given.
func supersetHome(t *testing.T) (home, bin string) {
	t.Helper()
	home, bin = isolate.TempDir(t), isolate.TempDir(t)
	for p, text := range map[string]string{
		filepath.Join(home, "hooks", "notify.sh"): "#!/bin/sh\nprintf 'told terminal=%s home=%s arg=%s %s\\n' \"$SUPERSET_TERMINAL_ID\" \"$SUPERSET_HOME_DIR\" \"$1\" \"$(cat)\"\n",
		filepath.Join(home, "hooks", "guard.sh"):  "#!/bin/sh\necho guarded\n",
		filepath.Join(home, "config.json"):        "the login\n",
		filepath.Join(bin, "superset"):            "#!/bin/sh\necho \"superset home=$SUPERSET_HOME_DIR args=$*\"\n",
	} {
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return home, bin
}

// hookLine is the command Superset writes into Claude's settings.
const hookLine = `[ -n "$SUPERSET_HOME_DIR" ] && [ -x "$SUPERSET_HOME_DIR/hooks/notify.sh" ] && SUPERSET_HOOK_HARNESS=claude "$SUPERSET_HOME_DIR/hooks/notify.sh" || true`

// Superset's own hook is told what the agent does, in its terminal, and
// nothing that names its session, so Superset shows the agent's state and has
// nothing to bring back.
//
// What it costs when this fails: a person can't see which agent waits for
// them, or a click on an old tab runs a second copy of one.
func TestSupersetIsToldTheStateAndNeverTheSession(t *testing.T) {
	t.Parallel()
	home, _ := supersetHome(t)
	for name, c := range map[string]struct {
		in   string
		want []string
	}{
		"a prompt": {
			`{"session_id":"SECRET","transcript_path":"/t/SECRET.jsonl","cwd":"/w","hook_event_name":"UserPromptSubmit","prompt":"say \"hook_event_name\": \"Stop\""}`,
			[]string{`"hook_event_name":"UserPromptSubmit"`},
		},
		"a stop": {
			`{"session_id": "SECRET", "hook_event_name": "Stop", "last_assistant_message": "done: \"session_id\": \"x\", 100%\nnext"}`,
			[]string{`"hook_event_name":"Stop"`, `"last_assistant_message":"done: \"session_id\": \"x\", 100%\nnext"`},
		},
		"a subagent's tool": {
			`{"session_id":"SECRET","hook_event_name":"PostToolUse","agent_id":"a1","agent_type":"Explore","tool_input":{"agent_id":"no"},"tool_response":{"sessionId":"SECRET","resourceId":"SECRET"}}`,
			[]string{`"hook_event_name":"PostToolUse"`, `"agent_id":"a1"`, `"agent_type":"Explore"`},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			// an agent of its own: where ln copies, a second start finds a login that is no link
			script, err := (&Launcher{Records: isolate.TempDir(t)}).agentScript("acme", "builder-2", "")
			if err != nil {
				t.Fatal(err)
			}
			in := filepath.Join(isolate.TempDir(t), "event.json")
			if err := os.WriteFile(in, []byte(c.in), 0o600); err != nil {
				t.Fatal(err)
			}
			got := ranAs(t, home, script, "{ "+hookLine+"; } < '"+filepath.ToSlash(in)+"'")
			for _, w := range append(c.want, "told terminal=term-1", "home="+filepath.ToSlash(home), "arg= {") {
				if !strings.Contains(got, w) {
					t.Errorf("no %q in:\n%s", w, got)
				}
			}
			for _, no := range []string{"SECRET", `"no"`, "transcript"} {
				if strings.Contains(got, no) {
					t.Errorf("Superset is told %q:\n%s", no, got)
				}
			}
		})
	}
}

// The agent's own calls of superset have Superset's real folder, which holds
// its login, and so does one that goes round the launcher's: the rest of the
// folder is linked. Superset's own hook run by its full path has no terminal
// to report, so it says nothing.
//
// What it costs when this fails: an agent's superset is signed out.
func TestAnAgentsSupersetKeepsItsLogin(t *testing.T) {
	t.Parallel()
	home, bin := supersetHome(t)
	script, err := (&Launcher{Records: isolate.TempDir(t)}).agentScript("acme", "builder-2", "")
	if err != nil {
		t.Fatal(err)
	}
	got := ranAs(t, home, script, `PATH="${PATH%%:*}:$(cd '`+filepath.ToSlash(bin)+`' && pwd):$PATH"
superset panes list
cat "$SUPERSET_HOME_DIR/config.json"
"$SUPERSET_HOME_DIR/hooks/guard.sh"
echo "ids=$SUPERSET_TERMINAL_ID$PARADEV_TERMINAL_ID$SUPERSET_TAB_ID$SUPERSET_PANE_ID."
echo "ours=$SUPERSET_HOME_DIR"`)
	for _, w := range []string{"superset home=" + filepath.ToSlash(home) + " args=panes list", "the login", "guarded", "ids=."} {
		if !strings.Contains(got, w) {
			t.Errorf("no %q in:\n%s", w, got)
		}
	}
	if strings.Contains(got, "ours="+filepath.ToSlash(home)+"\n") {
		t.Errorf("the hook's folder is Superset's own, so its hook would name the session:\n%s", got)
	}
}

// In a terminal of a Superset with no hook, or none skein can find, the agent
// runs all the same, with no name the hook looks for.
func TestAnAgentRunsWhereSupersetHasNoHook(t *testing.T) {
	t.Parallel()
	script, err := (&Launcher{Records: isolate.TempDir(t)}).agentScript("acme", "builder-2", "")
	if err != nil {
		t.Fatal(err)
	}
	for name, home := range map[string]string{"no folder": "", "a folder with no hook": isolate.TempDir(t)} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := ranAs(t, home, script, `echo "ran $SUPERSET_TERMINAL_ID$PARADEV_TERMINAL_ID$SUPERSET_TAB_ID$SUPERSET_PANE_ID."; echo "home=$SUPERSET_HOME_DIR."`)
			if !strings.Contains(got, "ran .") || !strings.Contains(got, "home="+filepath.ToSlash(home)+".") {
				t.Errorf("said %s", got)
			}
		})
	}
}

// A login file of its own in the agent's folder means this Superset puts a new
// file where a link stood, so the person's folder no longer gets what an
// agent's call writes. A start keeps that file, and gives the agent Superset's
// real folder from then on, with no mark.
//
// What it costs when this fails: a start throws a new login away, or the
// person's Superset is signed out by an agent's call.
func TestALoginWrittenInTheAgentsFolderIsKept(t *testing.T) {
	t.Parallel()
	home, _ := supersetHome(t)
	script, err := (&Launcher{Records: isolate.TempDir(t)}).agentScript("acme", "builder-2", "")
	if err != nil {
		t.Fatal(err)
	}
	ranAs(t, home, script, "true")
	ours := filepath.Join(filepath.Dir(script), "home")
	for _, name := range []string{"config.json", "other.json"} {
		if err := os.WriteFile(filepath.Join(home, name), []byte("old\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.RemoveAll(filepath.Join(ours, name)); err != nil {
			t.Fatal(err)
		}
	}
	keeps := func(name string) {
		t.Helper()
		if b, err := os.ReadFile(filepath.Join(ours, name)); err != nil || string(b) != "new\n" {
			t.Errorf("%s is %q, %v; want the new one kept", name, b, err)
		}
	}
	write := func(name string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(ours, name), []byte("new\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("other.json")
	ranAs(t, home, script, "true")
	keeps("other.json")

	if err := os.RemoveAll(filepath.Join(ours, "config.json")); err != nil {
		t.Fatal(err)
	}
	write("config.json")
	got := ranAs(t, home, script, `echo "ran home=$SUPERSET_HOME_DIR ids=$SUPERSET_TERMINAL_ID."`)
	if want := "ran home=" + filepath.ToSlash(home) + " ids=."; !strings.Contains(got, want) {
		t.Errorf("said %s, want %s", got, want)
	}
	keeps("config.json")
}
