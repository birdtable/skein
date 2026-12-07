//go:build cgo

package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// The program answers a guard's question with the hook's own code: a
// question whose fleet's roster it can't read is refused by the closed
// guard, in the words and exit status Claude Code reads, and the answer
// comes only once the fleet's database took its row.
//
// What it costs when this fails: the engine answers every guard with
// nothing, which the runtime reads as a yes.
func TestTheEngineAnswersAGuardsQuestion(t *testing.T) {
	t.Parallel()
	home := testkit.ShortDir(t)
	env := map[string]string{"HOME": home, "XDG_STATE_HOME": filepath.Join(home, "s"), "XDG_RUNTIME_DIR": filepath.Join(home, "r")}
	ctx, cancel := context.WithCancel(t.Context())
	said := &syncBuffer{wrote: make(chan struct{}, 1)}
	done := make(chan int, 1)
	go func() { done <- run(ctx, nil, func(k string) string { return env[k] }, said) }()
	t.Cleanup(func() { cancel(); <-done })
	limit := time.After(10 * time.Second)
	for !strings.Contains(said.String(), "listening at ") {
		select {
		case <-said.wrote:
		case code := <-done:
			done <- code
			if strings.Contains(said.String(), door.ErrNotHere.Error()) {
				t.Skip("this system has no Unix socket, and the engine says so") //nolint:forbidigo // tests.admission.5: Windows has no Unix socket; the refusal is what it gives
			}
			t.Fatalf("it exited %d before it listened: %q", code, said.String())
		case <-limit:
			t.Fatalf("it did not listen within 10 s: %q", said.String())
		}
	}
	addr := strings.TrimSpace(strings.SplitN(said.String(), "listening at ", 2)[1])
	file := filepath.Join(home, "skein.toml")
	if err := os.WriteFile(file, []byte("[project]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code := ownAcme(t, addr, file); code != http.StatusOK {
		t.Fatalf("own acme: %d", code)
	}

	payload := base64.StdEncoding.EncodeToString([]byte(`{"hook_event_name":"PreToolUse","session_id":"s-1","tool_name":"AskUserQuestion","tool_input":{}}`))
	code, body := post(t, addr, spec.HookAskPath, fmt.Sprintf(
		`{"contract":%d,"id":"q1","runtime":"claude","event":"PreToolUse","guard":"ask","caller":{"project":"acme","agent":"builder-2","launch_contract":"2"},"payload":%q,"started":"2026-12-07T06:00:00Z"}`,
		spec.ContractVersion, payload))
	var a spec.HookAnswer
	if err := json.Unmarshal([]byte(body), &a); code != http.StatusOK || err != nil {
		t.Fatalf("the question: %d %s (%v)", code, body, err)
	}
	if a.Decision != spec.HookRefuse || !strings.Contains(a.Reason, "acme is not in the registry") ||
		!strings.Contains(string(a.Stdout), `"permissionDecision":"deny"`) || a.Exit != 0 {
		t.Errorf("the answer is %+v (stdout %q), want the ask guard's refusal of a roster it can't read", a, a.Stdout)
	}
}
