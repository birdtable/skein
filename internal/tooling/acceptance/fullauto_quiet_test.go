package acceptance

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
)

// fullAutoQuiet is the quiet hours' part of the full-auto case: inside [notify] quiet, with no
// kind urgent, the round's notice to the operator is a row held until the span ends, and the
// operator's channel takes no POST. The span is the hours around now, so the case holds at any
// time of day. That the info notices of a digest span go as one is the notice round's own
// (TestInfoIsHeldForTheDigestAndSentOnceAsOne), which no run through the binary can wait for.
func fullAutoQuiet(t *testing.T) {
	t.Parallel()
	dir, env, run := unkeptFleetMachine(t)
	posts := ntfyFake(t)
	enginetest.Start(t, dir, env)
	if r := run("init", "--project", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	notifyAt(t, env, posts.url)
	now := time.Now()
	span := fmt.Sprintf("%s-%s", now.Add(-2*time.Hour).Format("15:04"), now.Add(2*time.Hour).Format("15:04"))
	roster := filepath.Join(dir, "skein.toml")
	quiet := fmt.Sprintf("\n[notify]\nquiet = %q\nurgent = []\n\n[[notify.route]]\nkinds = [\"info\", \"ask\", \"approval\"]\nto = \"operator\"\nchannels = [\"push\"]\n", span)
	if err := os.WriteFile(roster, []byte(readFile(roster)+quiet), 0o600); err != nil {
		t.Fatal(err)
	}
	agents := filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents")
	pushed(t, filepath.Join(agents, "builder"))
	if r := run("setup", "--apply"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("start", "builder", "--apply"); r.Code != 0 || !strings.Contains(r.Out(), "started 1") {
		t.Fatalf("start --apply: exit %d:\n%s", r.Code, r.Out())
	}
	// The started agent has no hook event, which the fleet's first round tells the operator.
	engine := engineclient.AtSocket(filepath.Join(env["XDG_STATE_HOME"], "skein"))
	if _, err := engine.Own(t.Context(), spec.Fleet{Name: "tidy", File: roster}); err != nil {
		t.Fatal(err)
	}
	var held []spec.Notice
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end) && len(held) == 0; {
		rows, err := engine.OpenNotices(t.Context(), "tidy")
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range rows {
			if n.Agent == "builder" && n.To == "operator" {
				held = append(held, n)
			}
		}
		if len(held) == 0 {
			select {
			case <-t.Context().Done():
				t.Fatal(t.Context().Err())
			case <-time.After(100 * time.Millisecond):
			}
		}
	}
	if _, err := engine.LetGo(t.Context(), "tidy"); err != nil {
		t.Fatal(err)
	}
	done := clitest.ClaudeHooks(t, env, "tidy")
	r := run("stop", "builder", "--apply", "--wait", "20s")
	done()
	if r.Code != 0 {
		t.Fatalf("stop --apply: exit %d:\n%s", r.Code, r.Out())
	}
	if len(held) == 0 {
		t.Fatalf("no notice to the operator about builder in 30s, so this checked nothing")
	}
	for _, n := range held {
		if n.State != spec.NoticeHeld || !n.Due.After(now.Add(time.Hour)) {
			t.Errorf("inside quiet %s a notice is held to the span's end: %+v", span, n)
		}
	}
	if got := posts.all(); len(got) != 0 {
		t.Errorf("inside quiet %s with no kind urgent, the operator's channel took %d POSTs: %v", span, len(got), got)
	}
}
