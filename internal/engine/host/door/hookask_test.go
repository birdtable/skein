package door

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// decider is a keeper that answers hooks, and keeps each question.
type decider struct {
	keeper
	asked []spec.HookAsk
}

func (d *decider) Decide(_ context.Context, ask spec.HookAsk) (spec.HookAnswer, error) {
	d.asked = append(d.asked, ask)
	return spec.HookAnswer{Contract: spec.DoorVersion, Decision: spec.HookAllow}, nil
}

// The door holds a hook's question to its own number alone: a session's
// launch contract, the hook and brief's, is the decider's to read, so a door
// raised past a session's start refuses none of its events, and a question
// of another door number is refused before it reaches the decider.
//
// What it costs when this fails: raising the door number refuses every hook
// of every session started before it, or a question the engine can't read
// is decided.
func TestAHookAskIsHeldToTheDoorNumberAlone(t *testing.T) {
	t.Parallel()
	d := &decider{}
	h := Handler(d)
	ask := func(door int, launch string) string {
		return fmt.Sprintf(`{"contract":%d,"runtime":"claude","event":"PreToolUse","caller":{"agent":"builder-2","launch_contract":%q},"started":"2026-12-08T06:00:00Z"}`, door, launch)
	}
	for _, c := range []struct {
		what   string
		body   string
		status int
	}{
		{"a session launched under this contract", ask(spec.DoorVersion, strconv.Itoa(spec.ContractVersion)), http.StatusOK},
		{"a session launched under another contract", ask(spec.DoorVersion, strconv.Itoa(spec.ContractVersion+1)), http.StatusOK},
		{"a question of another door number", ask(spec.DoorVersion+1, strconv.Itoa(spec.ContractVersion)), http.StatusConflict},
	} {
		code, body := call(t, h, http.MethodPost, spec.HookAskPath, c.body)
		if code != c.status {
			t.Errorf("%s: %d %s, want %d", c.what, code, body, c.status)
		}
		if c.status == http.StatusConflict && !strings.Contains(body, strconv.Itoa(spec.DoorVersion+1)) {
			t.Errorf("%s: %s names no door number", c.what, body)
		}
	}
	if len(d.asked) != 2 || d.asked[1].Caller.LaunchContract != strconv.Itoa(spec.ContractVersion+1) {
		t.Errorf("the decider was asked %+v, want the two questions of this door, each with its launch's contract", d.asked)
	}
}
