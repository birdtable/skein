package acceptance

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/machine"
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
	m, err := machine.ParseConfig(mt, []byte(readFile(mt)))
	if err != nil {
		t.Fatal(err)
	}
	retries, gap := m.Notify.RetryCount(), m.Notify.RetryGapDuration()
	roster, _, _ := leadFleet(t, dir, env, run, "", "every = \"10s\"\n")
	if r := run("start", "builder", "--apply"); r.Code != 0 || !strings.Contains(r.Out(), "started 1") {
		t.Fatalf("start builder: exit %d:\n%s", r.Code, r.Out())
	}
	b, err := os.ReadFile(filepath.Join(env["XDG_STATE_HOME"], "skein", "tidy", "agents", "builder", "launch.json"))
	var l struct{ Session string }
	if err != nil || json.Unmarshal(b, &l) != nil || l.Session == "" {
		t.Fatalf("builder's launch: %v %s", err, b)
	}
	hook := map[string]string{"SKEIN_PROJECT": "tidy", "SKEIN_AGENT": "builder"}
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
				t.Fatalf("%s: not within %s; builder's inbox: %s\nlead's inbox: %s\nstatus:\n%s", what, within,
					enginetest.Inbox(t, env, "tidy", "builder"), enginetest.Inbox(t, env, "tidy", "lead"), run("status").Out())
			}
			select {
			case <-t.Context().Done():
				t.Fatal(t.Context().Err())
			case <-time.After(200 * time.Millisecond):
			}
		}
	}
	engineOwns(t, env, roster)

	// each failed turn continued, up to turn_retries
	for i := 1; i <= retries; i++ {
		failed("server_error")
		want := "continue: your last turn ended on server_error"
		until("skein's continue of failed turn "+string(rune('0'+i)), gap+2*time.Minute, func() bool {
			return strings.Count(enginetest.Inbox(t, env, "tidy", "builder"), want) >= i
		})
	}
	// one more, and the lead is told, and builder continued no more
	failed("server_error")
	until("the lead told of a run of failed turns", gap+2*time.Minute, func() bool {
		return strings.Contains(enginetest.Inbox(t, env, "tidy", "lead"), "continues no more")
	})
	if got := strings.Count(enginetest.Inbox(t, env, "tidy", "builder"), "continue: your last turn ended"); got != retries {
		t.Errorf("builder was continued %d times, want turn_retries, %d", got, retries)
	}

	// the account's limit ends a turn: limited until the full window resets
	failed("rate_limit")
	until("status shows builder limited until its reset", 2*time.Minute, func() bool {
		return strings.Contains(run("status").Out(), "limit, until ")
	})
}
