//go:build cgo

package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/dirs"
	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// The program as it is built holds an agent's notes in the fleet's
// database: a message the Host puts into builder-2's inbox is held there,
// moving builder-2's wake file and writing no inbox file, and a note held,
// handed out and dropped through the socket reads back, every field, as
// the fleet's one writer committed it.
//
// What it costs when this fails: a note waits in a file the hook no longer
// reads, or the hook is never woken for it, or reads an inbox the Host
// never wrote.
func TestTheEnginesInboxHoldsANoteUntilItIsTaken(t *testing.T) {
	t.Parallel()
	b, home := built(t)
	_, addr := listening(t, b)
	file := filepath.Join(home, "skein.toml")
	if err := os.WriteFile(file, []byte("[project]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := engineclient.New(addr, engineclient.Dial{})
	ctx := t.Context()
	if _, err := c.Own(ctx, spec.Fleet{Name: "acme", File: file}); err != nil {
		t.Fatalf("own acme: %v", err)
	}
	machine, at := event.LocalMachine(), time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	if err := c.PutAgentState(ctx, spec.AgentState{Project: "acme", Agent: "builder-2", Machine: machine, State: spec.AgentRunning,
		Session: "s-1", Launcher: "tmux", Since: at, Seen: at}); err != nil {
		t.Fatalf("builder-2's row: %v", err)
	}
	if _, err := c.Send(ctx, spec.HostMessage{ID: "send-1", Project: "acme", From: "hub", To: "builder-2", Text: "take #7", At: at}); err != nil {
		t.Fatalf("a message for builder-2: %v", err)
	}
	d, err := dirs.ReadHere(func(k string) string {
		return placed(map[string]string{"HOME": home, "XDG_STATE_HOME": filepath.Join(home, "s"), "XDG_CONFIG_HOME": filepath.Join(home, "c"), "XDG_RUNTIME_DIR": filepath.Join(home, "r")})[k]
	})
	if err != nil {
		t.Fatal(err)
	}
	wake, err := tableInbox().Watched(d, "acme", "builder-2")
	if err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(wake); err != nil || len(b) == 0 {
		t.Errorf("builder-2's wake file after the Host held its note: %q, %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(wake), "inbox.jsonl")); err == nil {
		t.Error("the Host wrote builder-2's note to an inbox file")
	}
	quiet := spec.HeldNote{Project: "acme", Machine: machine, Agent: "builder-2", Quiet: true, Seen: "open", Hold: "30m0s",
		ID: "watch-2", At: at.Add(time.Minute), From: "skein", Text: "ci passed", Ticket: "acme/app#7"}
	if err := c.HoldNote(ctx, quiet); err != nil {
		t.Fatalf("hold a quiet note: %v", err)
	}
	if err := c.HandNotes(ctx, "acme", machine, "builder-2", []string{"send-1"}, at.Add(time.Hour)); err != nil {
		t.Fatalf("hand send-1 out: %v", err)
	}
	got, err := c.HeldNotes(ctx, "acme", machine, "builder-2")
	if err != nil || len(got) != 2 || got[0].ID != "send-1" || got[0].Text != "take #7" || got[0].From != "hub" ||
		!got[0].Handed.Equal(at.Add(time.Hour)) || got[1].Seq <= got[0].Seq || got[1].ID != quiet.ID || got[1].Hold != quiet.Hold || got[1].Ticket != quiet.Ticket {
		t.Fatalf("builder-2's inbox: %+v, %v", got, err)
	}
	if err := c.DropNotes(ctx, "acme", machine, "builder-2", spec.LetGo{IDs: []string{"send-1"}, At: at.Add(2 * time.Hour)}); err != nil {
		t.Fatalf("drop send-1: %v", err)
	}
	if got, err := c.HeldNotes(ctx, "acme", machine, "builder-2"); err != nil || len(got) != 1 || got[0].ID != quiet.ID {
		t.Errorf("builder-2's inbox once send-1 is taken: %+v, %v", got, err)
	}
	if err := c.HoldNote(ctx, spec.HeldNote{Project: "acme", Machine: machine, Agent: "builder-2"}); err == nil {
		t.Error("a note with no id was held")
	}
}

// tableInbox is the inbox the skein program wires: the fleets' inbox
// tables, through the socket of the engine on the state folder it is
// given.
func tableInbox() inbox.Rows {
	return inbox.Rows{Open: func(state, _ string) (spec.InboxRows, error) { return engineclient.AtSocket(state), nil },
		Machine: event.LocalMachine, Now: time.Now}
}

// The inbox the Engine's hook answers post through is a hook's: a note
// waits within the hook's budget (R9), never a command's write wait.
//
// What it costs when this fails: a SendMessage the Engine holds for an
// asleep agent waits 30 s on a slow socket, past the hook's budget, and the
// tool call is refused as if skein were down.
func TestTheEnginesHookAnswersPostAsAHook(t *testing.T) {
	t.Parallel()
	if !answersInbox("box").Hook {
		t.Error("the Engine's hook answers post through a command's inbox, with a command's write wait")
	}
}
