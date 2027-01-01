//go:build cgo

package main

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/databaseclient"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A hook call costs the fleet's database this many transactions, counted by
// skein-database as it is built: a guard's decision and its event are two, a
// call that only records is one however many events it keeps, and a prompt
// moves its agent's state as well. The middle of five calls each, since a
// round of the fleet's loop writes beside some of them.
//
// What it costs when this fails: each tool call of each agent writes the
// database's log once more, which is what a busy fleet's processor time goes to.
func TestAHookCallCostsNoMoreTransactions(t *testing.T) {
	t.Parallel()
	ctx, client, state := quietFleet(t, 6)
	program := databaseclient.At(state)
	t.Cleanup(program.Close)
	n := 0
	for _, c := range []struct {
		event, guard, more string
		most               int64
	}{
		{"PreToolUse", "gate", `,"tool_name":"Bash","tool_use_id":"use-%d","tool_input":{"command":"ls"}`, 2},
		{"PreToolUse", "", `,"tool_name":"Read","tool_use_id":"use-%d","tool_input":{"file_path":"/work/a.go"}`, 1},
		{"PostToolUse", "", `,"tool_name":"Read","tool_use_id":"use-%d","tool_input":{"file_path":"/work/a.go"},"tool_response":{"stdout":"x"}`, 1},
		{"UserPromptSubmit", "", `,"prompt":"take ticket %d"`, 2},
		{"Stop", "", `,"last_assistant_message":"ticket %d is done"`, 1},
	} {
		var each []int64
		for range 5 {
			n++
			before := settledCommits(ctx, t, program, 0)
			payload := fmt.Sprintf(`{"session_id":"11111111-1111-4111-8111-000000000000","cwd":"/work","permission_mode":"default","hook_event_name":%q`+c.more+`}`, c.event, n)
			if _, err := client.AskHook(ctx, spec.HookAsk{Contract: spec.DoorVersion, ID: "call-" + strconv.Itoa(n), Runtime: "claude", Event: c.event, Guard: c.guard,
				Caller:  spec.HookCaller{Project: "acme", Agent: "builder-1", LaunchContract: strconv.Itoa(spec.ContractVersion), PID: os.Getpid()},
				Payload: []byte(payload), Started: time.Now()}); err != nil {
				t.Fatalf("%s: %v", c.event, err)
			}
			each = append(each, settledCommits(ctx, t, program, before+1)-before)
		}
		t.Logf("%s %s: %v transactions", c.event, c.guard, each)
		slices.Sort(each)
		if middle := each[len(each)/2]; middle > c.most {
			t.Errorf("%s %s: %d transactions a call, %v each, want at most %d", c.event, c.guard, middle, each, c.most)
		}
	}
}

// settledCommits is how many transactions acme's database has had, at least
// least, once no event waits and the count has stood still for 300 ms.
func settledCommits(ctx context.Context, t *testing.T, program *databaseclient.Program, least int64) int64 {
	t.Helper()
	was, since := int64(-1), time.Now()
	for {
		h, err := program.Health(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if now := h.Commits[spec.DatabaseNameOf("acme")]; now != was || now < least || h.Waiting != 0 {
			was, since = now, time.Now()
		}
		if time.Since(since) > 300*time.Millisecond {
			return was
		}
		select {
		case <-ctx.Done():
			t.Fatalf("%d transactions and %d events waiting, want at least %d and none", was, h.Waiting, least)
		case <-time.After(20 * time.Millisecond):
		}
	}
}
