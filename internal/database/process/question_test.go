package process_test

import (
	"context"
	"errors"
	"io"
	"testing"

	"github.com/birdtable/skein/internal/adapters/databaseclient"
	"github.com/birdtable/skein/internal/database/process"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// listing is a machine database that lists one fleet, whose own database
// shows one agent.
type listing struct{}

func (listing) Open(context.Context, string) (io.Closer, error) { return listing{}, nil }
func (listing) Close() error                                    { return nil }

func (listing) Projects(context.Context) ([]spec.ProjectEntry, error) {
	return []spec.ProjectEntry{{Name: "acme"}}, nil
}
func (listing) RoomHeld(context.Context, string) ([]spec.RoomHolding, error) { return nil, nil }

func (listing) AgentsShown(context.Context, string) ([]spec.AgentShown, error) {
	return []spec.AgentShown{{Agent: "hub"}}, nil
}

func (listing) Usage(context.Context, spec.UsageAsk) (spec.FleetUsage, error) {
	return spec.FleetUsage{}, nil
}

func (listing) LedgerPicked(context.Context, string, spec.LedgerPick, io.Writer) error { return nil }

// A shared question is answered over the socket with how good the answer is,
// and a name nothing has is refused.
func TestASharedQuestionIsAnsweredOverTheSocket(t *testing.T) {
	t.Parallel()
	p := serve(t, process.Config{Databases: listing{}, Waiting: func() (int, error) { return 3, nil }, Machine: "box"})
	c := databaseclient.At(p.config.State)
	t.Cleanup(c.Close)
	got, err := c.Question(t.Context(), spec.Question{Name: spec.QuestionFleets})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Fleets) != 1 || got.Fleets[0].Agents != 1 || got.AsOf.IsZero() || got.Covers.Says == "" {
		t.Errorf("fleets: %+v", got)
	}
	if got.Standing.EventsWaiting != 3 || got.Standing.EngineAwaySince.IsZero() {
		t.Errorf("how good it is: %+v", got.Standing)
	}
	if _, err := c.Question(t.Context(), spec.Question{Name: spec.QuestionAgents, Fleet: "tidy"}); !errors.Is(err, spec.ErrUnknownName) {
		t.Errorf("an unlisted fleet: %v", err)
	}
}
