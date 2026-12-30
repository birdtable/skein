package hook

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/app/hooks"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// awsKey is an AWS access key's shape, built so the file holds none.
func awsKey() string { return "AKIA" + strings.Repeat("Q", 16) }

func postBash(stdout string) string {
	out, _ := json.Marshal(map[string]string{"stdout": stdout, "stderr": ""})
	return `{"session_id":"s1","tool_name":"Bash","tool_use_id":"t1","tool_response":` + string(out) + `}`
}

// The entry answers a Bash call's output with the placeholder where a
// rule fired (G-529), says which rule, and never prints the matched text.
func TestPostToolUseClearsABashOutput(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv
	x := newFixture(t, "builder-2", "building")
	if code := x.run(EvPostToolUse, "", postBash("region=us-west-1\nkey="+awsKey()+"\n")); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, x.err.String())
	}
	got := x.out.String()
	if !strings.Contains(got, "[redacted: aws-access-token]") || !strings.Contains(got, "region=us-west-1") {
		t.Errorf("the reply is %q: want the placeholder and the clean line", got)
	}
	if strings.Contains(got, awsKey()) || strings.Contains(x.err.String(), awsKey()) {
		t.Errorf("the matched text came out: %q", got)
	}
	var cleared bool
	for _, e := range x.events {
		if e.Kind == spec.SpoolGuardDecision && e.Str("guard") == "redact" && strings.Contains(e.Str("reason"), "aws-access-token") {
			cleared = true
		}
		if strings.Contains(e.Str("reason"), awsKey()) {
			t.Errorf("the record holds the matched text: %v", e)
		}
	}
	if !cleared || x.kinds()[len(x.kinds())-1] != spec.SpoolToolAfter {
		t.Errorf("recorded %v: want the clearing, then the tool.after line", x.kinds())
	}
}

// A clean output and a tool the table does not name pass untouched.
func TestPostToolUseLeavesACleanOutput(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv
	x := newFixture(t, "builder-2", "building")
	x.run(EvPostToolUse, "", postBash("ok\n"))
	if x.out.Len() != 0 {
		t.Errorf("a clean output was answered: %q", x.out.String())
	}
	x.run(EvPostToolUse, "", strings.Replace(postBash(awsKey()), `"Bash"`, `"Glob"`, 1))
	if x.out.Len() != 0 {
		t.Errorf("a tool the table does not name was answered: %q", x.out.String())
	}
}

// R9: where the roster or the set cannot be read, the output passes as the
// tool gave it, exit 0, and the failure is recorded.
func TestPostToolUseFailsOpenWhenTheSetCannotBeRead(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv
	for name, set := range map[string]func(*fixture){ //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv
		"roster": func(x *fixture) { x.loadErr = errors.New("skein.toml: line 3") },
		"set": func(x *fixture) {
			x.d.Redaction = func(*roster.Formation) (hooks.Redaction, error) {
				return hooks.Redaction{}, errors.New("a pattern does not compile")
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			x := newFixture(t, "builder-2", "building")
			set(x)
			if code := x.run(EvPostToolUse, "", postBash("key="+awsKey())); code != 0 {
				t.Fatalf("exit %d: a hook that only records fails open", code)
			}
			if x.out.Len() != 0 {
				t.Errorf("answered with %q", x.out.String())
			}
			var unread bool
			for _, e := range x.events {
				unread = unread || (e.Kind == spec.SpoolGuardUnread && strings.Contains(e.Str("reason"), "not cleared"))
			}
			if !unread {
				t.Errorf("the failure was not recorded: %v", x.kinds())
			}
		})
	}
}
