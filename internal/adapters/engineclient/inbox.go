package engineclient

import (
	"context"
	"encoding/json"
	"fmt"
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

// HeldNotes is spec.InboxRows': agent's held notes, by mark, as the engine
// has committed them, every page of them; spec.ErrEngineNotOwned when it
// does not own the fleet.
func (c Client) HeldNotes(ctx context.Context, project, machine, agent string) ([]spec.HeldNote, error) {
	return c.heldNotes(ctx, spec.EngineInboxAsk{Contract: spec.DoorVersion, Project: project, Machine: machine, Agent: agent}, nil)
}

var _ spec.InboxWaiter = Client{}

// HeldNotesWithin is spec.InboxWaiter's: HeldNotes, its first page held
// open up to wait for the agent's inbox to empty.
func (c Client) HeldNotesWithin(ctx context.Context, project, machine, agent string, wait time.Duration) ([]spec.HeldNote, error) {
	wait = min(max(wait, 0), spec.EngineWaitMost)
	return c.heldNotes(ctx, spec.EngineInboxAsk{Contract: spec.DoorVersion, Project: project, Machine: machine, Agent: agent}, &wait)
}

var _ spec.InboxNoteWaiter = Client{}

// NoteWithin is spec.InboxNoteWaiter's: one call, held open up to wait, and
// the first page of the notes it answers, which a caller reads on from by
// asking after the last.
func (c Client) NoteWithin(ctx context.Context, project, machine, agent string, after int64, wait time.Duration) ([]spec.HeldNote, error) {
	wait = min(max(wait, 0), spec.EngineNoteWaitMost)
	body, err := json.Marshal(spec.EngineInboxAsk{Contract: spec.DoorVersion, Project: project, Machine: machine, Agent: agent, After: &after})
	if err != nil {
		return nil, err
	}
	var got spec.EngineInbox
	path := spec.EngineInboxHeldPath + "?until=note&wait=" + wait.String()
	if _, err := c.exchange(ctx, http.MethodPost, path, body, wait, map[int]any{http.StatusOK: &got}); err != nil {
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

// NudgeNotes is spec.InboxNoteWaiter's: a hand-out that names no note.
func (c Client) NudgeNotes(ctx context.Context, project, machine, agent string, at time.Time) error {
	return c.HandNotes(ctx, project, machine, agent, nil, at)
}

// heldNotes is every page of the notes ask names, the first held up to
// wait where it is not nil, the next each asked after the last note of the
// one before.
func (c Client) heldNotes(ctx context.Context, ask spec.EngineInboxAsk, wait *time.Duration) ([]spec.HeldNote, error) {
	out := []spec.HeldNote{}
	for {
		body, err := json.Marshal(ask)
		if err != nil {
			return nil, err
		}
		var got spec.EngineInbox
		if wait != nil {
			_, err = c.exchange(ctx, http.MethodPost, spec.EngineInboxHeldPath+"?wait="+wait.String(), body, *wait, map[int]any{http.StatusOK: &got})
		} else {
			err = c.call(ctx, http.MethodPost, spec.EngineInboxHeldPath, body, &got)
		}
		if err == nil {
			err = contract(got.Contract)
		}
		if err != nil {
			return nil, err
		}
		for _, n := range got.Notes {
			out = append(out, n.Note())
		}
		if !got.More {
			return out, nil
		}
		if len(got.Notes) == 0 {
			return nil, fmt.Errorf("skein-engine says more of %s's notes follow an empty page", ask.Agent)
		}
		ask.After, wait = new(got.Notes[len(got.Notes)-1].Seq), nil
	}
}

var _ spec.InboxFleetRows = Client{}

// FleetHeldNotes is spec.InboxFleetRows': every agent's held notes of
// project, by agent and then by mark, every page of them in as few calls as
// the door's pages take.
func (c Client) FleetHeldNotes(ctx context.Context, project, machine string) ([]spec.HeldNote, error) {
	ask := spec.EngineInboxAsk{Contract: spec.DoorVersion, Project: project, Machine: machine}
	out := []spec.HeldNote{}
	for {
		body, err := json.Marshal(ask)
		if err != nil {
			return nil, err
		}
		var got spec.EngineInbox
		err = c.call(ctx, http.MethodPost, spec.EngineInboxFleetPath, body, &got)
		if err == nil {
			err = contract(got.Contract)
		}
		if err != nil {
			return nil, err
		}
		for _, n := range got.Notes {
			out = append(out, n.Note())
		}
		if !got.More {
			return out, nil
		}
		if len(got.Notes) == 0 {
			return nil, fmt.Errorf("skein-engine says more of %s's notes follow an empty page", project)
		}
		last := got.Notes[len(got.Notes)-1]
		ask.Agent, ask.After = last.Agent, new(last.Seq)
	}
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
