package acceptance

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// fullAutoLimit is the limit part of the full-auto case. A turn the API ended with an error
// that is not the account's is continued by skein, machine.toml's turn_retry_gap after it, up to
// turn_retries times in a row; the next is told to the agent's lead and continued no more. A
// turn the account's usage limit ended shows the agent as limited until its full window resets,
// never idle, so nothing reads it as stalled while it waits.
func fullAutoLimit(t *testing.T) {
	t.Parallel()
	dir, env, run := unkeptFleetMachine(t)
	accountsAt(t, env, 100)
	office := clitest.SignedIn(t, isolate.TempDir(t))
	enginetest.Start(t, dir, env)
	mt := filepath.Join(env["XDG_CONFIG_HOME"], "skein", "machine.toml")
	more := "\n[accounts]\nhomes = [{ label = \"office\", dir = \"" + office + "\", account = \"1\" }]\n\n[guards]\naccount = false\n\n" +
		"[notify]\nturn_retry_gap = \"1s\"\nturn_retries = 2\n"
	if err := os.WriteFile(mt, []byte(readFile(mt)+more), 0o600); err != nil {
		t.Fatal(err)
	}
	m, err := rostertree.ParseMachine(mt, []byte(readFile(mt)))
	if err != nil {
		t.Fatal(err)
	}
	retries, gap := m.Notify.RetryCount(), m.Notify.RetryGapDuration()
	leadFleet(t, dir, env, run, "", "every = \"10s\"\n")
	if r := run("agent", "start", "builder-1", "--apply"); r.Code != 0 || !strings.Contains(r.Out(), "started 1") {
		t.Fatalf("start builder-1: exit %d:\n%s", r.Code, r.Out())
	}
	l := struct{ Session string }{launchedSession(t, env, "tidy", "builder-1")}
	hook := map[string]string{"SKEIN_PROJECT": "tidy", "SKEIN_AGENT": "builder-1"}
	maps.Copy(hook, env)
	failed := func(why string) {
		t.Helper()
		in := `{"session_id": "` + l.Session + `", "hook_event_name": "StopFailure", "error": "` + why + `"}`
		if r := clitest.RunStdin(t, isolate.TempDir(t), hook, in, "hook", "claude", "StopFailure"); r.Code != 0 {
			t.Fatalf("StopFailure: exit %d:\n%s", r.Code, r.Out())
		}
	}
	until := func(what string, within time.Duration, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(within); !ok(); {
			if time.Now().After(end) {
				t.Fatalf("%s: not within %s; builder-1's inbox: %s\nlead's inbox: %s\nstatus:\n%s", what, within,
					enginetest.Inbox(t, env, "tidy", "builder-1"), enginetest.Inbox(t, env, "tidy", "lead"), run("fleet", "show").Out())
			}
			select {
			case <-t.Context().Done():
				t.Fatal(t.Context().Err())
			case <-time.After(200 * time.Millisecond):
			}
		}
	}
	keptByTheEngine(t, dir, env, run)

	// each failed turn continued, up to turn_retries
	for i := 1; i <= retries; i++ {
		failed("server_error")
		want := "continue: your last turn ended on server_error"
		until("skein's continue of failed turn "+string(rune('0'+i)), gap+2*time.Minute, func() bool {
			return strings.Count(enginetest.Inbox(t, env, "tidy", "builder-1"), want) >= i
		})
	}
	// one more, and the lead is told, and builder continued no more
	failed("server_error")
	until("the lead told of a run of failed turns", gap+2*time.Minute, func() bool {
		return strings.Contains(enginetest.Inbox(t, env, "tidy", "lead"), "continues no more")
	})
	if got := strings.Count(enginetest.Inbox(t, env, "tidy", "builder-1"), "continue: your last turn ended"); got != retries {
		t.Errorf("builder-1 was continued %d times, want turn_retries, %d", got, retries)
	}

	// the account's limit ends a turn: limited until the full window resets
	failed("rate_limit")
	until("status shows builder-1 limited until its reset", 2*time.Minute, func() bool {
		return strings.Contains(run("fleet", "show").Out(), "limit, until ")
	})
}
