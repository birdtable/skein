package transcript

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The last call's refusal by the classifier or a settings rule is read with
// its tool, rule and time, and nothing of the command. A hook's refusal, a
// person's, a call that ran after a refused one and a subagent's are none.
//
// What it costs when this fails: a seat left at its prompt by a refusal reads
// as idle with nothing wrong, or the refused command reaches the record.
func TestLastRefusal(t *testing.T) {
	t.Parallel()
	call := func(id, side string) string {
		return `{"type":"assistant","isSidechain":` + side + `,"message":{"content":[{"type":"tool_use","id":"` + id +
			`","name":"Bash","input":{"command":"post acme-planted-word"}}]}}`
	}
	result := func(id, extra, text string) string {
		return `{"type":"user","timestamp":"2026-11-03T09:00:00.000Z",` + extra +
			`"message":{"content":[{"type":"tool_result","tool_use_id":"` + id + `","content":"` + text + `"}]}}`
	}
	auto := `"toolDenialKind":"automode-blocked",`
	config := `"toolDenialKind":"permission-rule","permissionDecision":{"source":"config","circuitBreaker":"dangerousRemoval"},`
	// Two lines with the fields the runtime (2.1.2xx) wrote for them, every
	// value of a session, path and command made up: a settings rule on a part
	// of a shell line, which names no breaker, and its refusal to remove a
	// system path, which has no permissionDecision.
	written := func(decision, said string) string {
		return `{"parentUuid":"u0","isSidechain":false,"promptId":"p1","type":"user","message":{"role":"user","content":[` +
			`{"type":"tool_result","content":"` + said + `","is_error":true,"tool_use_id":"a"}]},"uuid":"u1",` +
			`"timestamp":"2026-11-03T09:00:00.000Z",` + decision + `"toolDenialKind":"permission-rule","toolUseResult":"Error: ` + said + `",` +
			`"sourceToolAssistantUUID":"u0","userType":"external","entrypoint":"cli","cwd":"/w/acme","sessionId":"s1","version":"2.1.286","gitBranch":"main"}`
	}
	rule := written(`"permissionDecision":{"decision":"reject","source":"config","reasonType":"subcommandResults",`+
		`"ruleSource":"projectSettings","reasonCode":"rule:projectSettings"},`, "Permission to use Bash with command post acme-planted-word has been denied.")
	protected := written("", "Remove-Item on system path '/acme' is blocked. This path is protected from removal.")
	other := written("", "PreToolUse:Bash hook error: acme says no")
	prompt := `{"type":"user","message":{"role":"user","content":"go on"}}`
	meta := `{"type":"user","isMeta":true,"message":{"role":"user","content":"a hook's words"}}`
	words := "Denied by the auto mode classifier. Reason: [Unauthorized Persistence]. post acme-planted-word"
	at := time.Date(2026, 11, 3, 9, 0, 0, 0, time.UTC)
	ran := []string{call("b", "false"), result("b", "", "ok")}
	side := []string{call("s", "true"), `{"isSidechain":true,` + result("s", "", "ok")[1:]}
	refused := []string{call("a", "false"), result("a", auto, words)}
	for _, c := range []struct {
		name  string
		lines []string
		want  spec.RefusedCall
		ok    bool
	}{
		{"the classifier", refused, spec.RefusedCall{Tool: "Bash", Rule: "Unauthorized Persistence", At: at}, true},
		{"a settings rule", []string{call("a", "false"), result("a", config, "no")}, spec.RefusedCall{Tool: "Bash", Rule: "dangerousRemoval", At: at}, true},
		{"a settings rule with no breaker", []string{call("a", "false"), rule}, spec.RefusedCall{Tool: "Bash", Rule: "rule:projectSettings", At: at}, true},
		{"a protected path", []string{call("a", "false"), protected}, spec.RefusedCall{Tool: "Bash", Rule: "protected path", At: at}, true},
		{"another line with no decision", []string{call("a", "false"), other}, spec.RefusedCall{}, false},
		{"a prompt after it", append(append([]string{}, refused...), prompt), spec.RefusedCall{}, false},
		{"the runtime's own line after it", append(append([]string{}, refused...), meta), spec.RefusedCall{Tool: "Bash", Rule: "Unauthorized Persistence", At: at}, true},
		{"a subagent's call after it", append(append([]string{}, refused...), side...), spec.RefusedCall{Tool: "Bash", Rule: "Unauthorized Persistence", At: at}, true},
		{"a call that ran after it", append(append([]string{}, refused...), ran...), spec.RefusedCall{}, false},
		{"a hook", []string{call("a", "false"), result("a", `"toolDenialKind":"permission-rule","permissionDecision":{"source":"hook"},`, "no")}, spec.RefusedCall{}, false},
		{"a person", []string{call("a", "false"), result("a", `"toolDenialKind":"user-rejected",`, "no")}, spec.RefusedCall{}, false},
	} {
		path := filepath.Join(isolate.TempDir(t), "s.jsonl")
		if err := os.WriteFile(path, []byte(strings.Join(c.lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		got, ok, err := LastRefusal(path)
		if err != nil || ok != c.ok || got != c.want {
			t.Errorf("%s: LastRefusal = %+v, %v, %v; want %+v, %v", c.name, got, ok, err, c.want, c.ok)
		}
	}
}
