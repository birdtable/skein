package spec

import (
	"encoding/json"
	"errors"
	"testing"
	"time"
)

// The messages as they cross the socket: a change to either shape is a
// change to the contract, made here on purpose.
//
// What it costs when this fails: a hook and an engine of one contract
// version read different fields.
func TestTheHookMessagesKeepTheirShape(t *testing.T) {
	t.Parallel()
	ask := HookAsk{Contract: 2, ID: "q1", Runtime: "claude", Event: "PreToolUse", Guard: "gate",
		Caller: HookCaller{Project: "acme", Agent: "builder-2", Run: "r1", StartID: "s1", InstanceOf: "builder", Config: "c1",
			LaunchContract: "2", Home: "/var/lib/acme", Account: "a1", AccountBy: "roster", PID: 7, Carried: 3, Marker: "m"},
		Payload: []byte(`{}`), Started: time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)}
	answer := HookAnswer{Contract: 2, Decision: HookRefuse, Reason: "not now", Stdout: []byte("o"), Stderr: []byte("e"), Exit: 2}
	for _, c := range []struct {
		message any
		want    string
	}{
		{ask, `{"contract":2,"id":"q1","runtime":"claude","event":"PreToolUse","guard":"gate","caller":{"project":"acme","agent":"builder-2","run":"r1","start_id":"s1","instance_of":"builder","config":"c1","launch_contract":"2","home":"/var/lib/acme","account":"a1","account_by":"roster","pid":7,"carried":3,"marker":"m"},"payload":"e30=","started":"2026-12-07T09:00:00Z"}`},
		{answer, `{"contract":2,"decision":"refuse","reason":"not now","stdout":"bw==","stderr":"ZQ==","exit":2}`},
	} {
		got, err := json.Marshal(c.message)
		if err != nil || string(got) != c.want {
			t.Errorf("%T is\n%s (%v), want\n%s", c.message, got, err, c.want)
		}
	}
}

// What it costs when this fails: an answer with no decision, or a refusal
// that says no why, is taken for an answer.
func TestAHookAnswerIsOneOfThreeDecisionsWithItsReason(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		answer HookAnswer
		ok     bool
	}{
		{HookAnswer{Decision: HookAllow}, true},
		{HookAnswer{Decision: HookRefuse, Reason: "not now"}, true},
		{HookAnswer{Decision: HookPrompt, Reason: "a person decides"}, true},
		{HookAnswer{Decision: HookRefuse}, false},
		{HookAnswer{Decision: HookPrompt}, false},
		{HookAnswer{}, false},
		{HookAnswer{Decision: "deny", Reason: "not now"}, false},
	} {
		err := c.answer.Check()
		if (err == nil) != c.ok || (err != nil && !errors.Is(err, ErrHookAnswer)) {
			t.Errorf("%+v: %v, want well formed %v", c.answer, err, c.ok)
		}
	}
}
