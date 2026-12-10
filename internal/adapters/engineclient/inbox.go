package engineclient

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.InboxRows = Client{}

// HoldNote is spec.InboxRows': n held in its fleet's inbox, returning once
// the engine has committed it; spec.ErrRefusedRow where the record refuses
// it.
func (c Client) HoldNote(ctx context.Context, n spec.HeldNote) error {
	return c.write(ctx, spec.EngineInboxHoldPath, spec.NoteOf(n))
}

// HeldNotes is spec.InboxRows': agent's held notes, oldest first, as the
// engine has committed them; spec.ErrEngineNotOwned when it does not own
// the fleet.
func (c Client) HeldNotes(ctx context.Context, project, machine, agent string) ([]spec.HeldNote, error) {
	body, err := json.Marshal(spec.EngineInboxAsk{Contract: spec.DoorVersion, Project: project, Machine: machine, Agent: agent})
	if err != nil {
		return nil, err
	}
	var got spec.EngineInbox
	if err := c.call(ctx, http.MethodPost, spec.EngineInboxHeldPath, body, &got); err != nil {
		return nil, err
	}
	if err := contract(got.Contract); err != nil {
		return nil, err
	}
	out := make([]spec.HeldNote, 0, len(got.Notes))
	for _, n := range got.Notes {
		out = append(out, n.Note())
	}
	return out, nil
}

var _ spec.InboxWaiter = Client{}

// HeldNotesWithin is spec.InboxWaiter's: HeldNotes, held open up to wait for
// the agent's inbox to empty.
func (c Client) HeldNotesWithin(ctx context.Context, project, machine, agent string, wait time.Duration) ([]spec.HeldNote, error) {
	wait = min(max(wait, 0), spec.EngineWaitMost)
	body, err := json.Marshal(spec.EngineInboxAsk{Contract: spec.DoorVersion, Project: project, Machine: machine, Agent: agent})
	if err != nil {
		return nil, err
	}
	var got spec.EngineInbox
	if _, err := c.exchange(ctx, http.MethodPost, spec.EngineInboxHeldPath+"?wait="+wait.String(), body, wait, map[int]any{http.StatusOK: &got}); err != nil {
		return nil, err
	}
	if err := contract(got.Contract); err != nil {
		return nil, err
	}
	out := make([]spec.HeldNote, 0, len(got.Notes))
	for _, n := range got.Notes {
		out = append(out, n.Note())
	}
	return out, nil
}

// HandNotes is spec.InboxRows': ids of agent's notes marked handed out at
// at, the first time kept.
func (c Client) HandNotes(ctx context.Context, project, machine, agent string, ids []string, at time.Time) error {
	return c.write(ctx, spec.EngineInboxHandPath, spec.EngineInboxAsk{Contract: spec.DoorVersion, Project: project, Machine: machine,
		Agent: agent, IDs: ids, At: at})
}

// DropNotes is spec.InboxRows': l's notes of agent's inbox let go.
func (c Client) DropNotes(ctx context.Context, project, machine, agent string, l spec.LetGo) error {
	return c.write(ctx, spec.EngineInboxDropPath, spec.EngineInboxAsk{Contract: spec.DoorVersion, Project: project, Machine: machine,
		Agent: agent, IDs: l.IDs, At: l.At, Why: l.Why})
}
