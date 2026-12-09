package acceptance

import (
	"encoding/json"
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

// fullAutoNotices is the notices part of the full-auto case: in a state marked unattended whose
// tell lists no kind, the round's notice to the operator is cut and the operator's channel takes
// no POST; once the state's tell lists that notice's kind, the same notice goes, as the one
// exception the roster configured.
func fullAutoNotices(t *testing.T) {
	t.Parallel()
	dir, env, run := unkeptFleetMachine(t)
	posts := ntfyFake(t)
	enginetest.Start(t, dir, env)
	if r := run("init", "--project", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	notifyAt(t, env, posts.url)
	roster := filepath.Join(dir, "skein.toml")
	base := readFile(roster) + "\n[phase]\nrepo = \"me/tidy\"\nfile = \"phase.json\"\nmax_age = \"1h\"\n\n" +
		"[[notify.route]]\nkinds = [\"info\", \"ask\", \"approval\"]\nto = \"operator\"\nchannels = [\"push\"]\n\n" +
		"[states.night]\nroles = [\"*\"]\nunattended = true\n"
	if err := os.WriteFile(roster, []byte(base), 0o600); err != nil {
		t.Fatal(err)
	}
	// the phase as a fetch an instant ago left it, young for the roster's max_age, so the round
	// reads it and fetches nothing
	cache, err := json.Marshal(map[string]any{"at": time.Now().UTC(), "body": json.RawMessage(`{"phase":"night","decision":"the operator, for the night"}`)})
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(env["XDG_STATE_HOME"], "skein", "tidy", "cache", "phase.json"), string(cache))
	agents := filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents")
	pushed(t, filepath.Join(agents, "builder"))
	if r := run("setup", "--apply"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("start", "builder", "--apply"); r.Code != 0 || !strings.Contains(r.Out(), "started 1") {
		t.Fatalf("start --apply: exit %d:\n%s", r.Code, r.Out())
	}
	// The started agent has no hook event, which the fleet's round tells the operator.
	engine := engineclient.AtSocket(filepath.Join(env["XDG_STATE_HOME"], "skein"))
	if _, err := engine.Own(t.Context(), spec.Fleet{Name: "tidy", File: roster}); err != nil {
		t.Fatal(err)
	}
	toOperator := func(state string) []spec.Notice {
		t.Helper()
		var got []spec.Notice
		for end := time.Now().Add(time.Minute); time.Now().Before(end) && len(got) == 0; {
			rows, err := engine.OpenNotices(t.Context(), "tidy")
			if err != nil {
				t.Fatal(err)
			}
			for _, n := range rows {
				if n.Agent == "builder" && n.To == "operator" && n.State == state {
					got = append(got, n)
				}
			}
			if len(got) == 0 {
				select {
				case <-t.Context().Done():
					t.Fatal(t.Context().Err())
				case <-time.After(100 * time.Millisecond):
				}
			}
		}
		return got
	}
	cut := toOperator(spec.NoticeCut)
	if len(cut) == 0 {
		t.Fatalf("no notice to the operator about builder was cut within a minute in the unattended state, so this checked nothing")
	}
	if got := posts.all(); len(got) != 0 {
		t.Errorf("in an unattended state whose tell lists nothing, the operator's channel took %d POSTs: %v", len(got), got)
	}

	// the exception: the state's tell lists the cut notice's kind, and it goes
	told := base + "tell = [\"" + cut[0].Kind + "\"]\n"
	if err := os.WriteFile(roster, []byte(told), 0o600); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(time.Minute); time.Now().Before(end) && len(posts.all()) == 0; {
		select {
		case <-t.Context().Done():
			t.Fatal(t.Context().Err())
		case <-time.After(100 * time.Millisecond):
		}
	}
	if got := posts.all(); len(got) == 0 {
		t.Errorf("with tell = [%q], the %s notice about builder never reached the operator's channel", cut[0].Kind, cut[0].Kind)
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
}
