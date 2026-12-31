package contract

import (
	"context"
	"errors"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// recorded is a runtime that answers from what it was given and records
// what it was asked to run or type: the port's promises, met by a fake that
// holds no program.
type recorded struct {
	ran, typed []string
	types      bool // StandDown types its request into the session, which the port forbids
}

func (*recorded) Name() string { return "recorded" }

func (r *recorded) Detect(context.Context) (spec.Info, error) {
	r.ran = append(r.ran, "recorded --version")
	return spec.Info{Path: "/box/bin/recorded", Version: "1.0.0"}, nil
}

func (*recorded) Caps() spec.CapabilitySet {
	return spec.CapabilitySet{spec.CapStatus: true, spec.CapSessionID: true}
}

func (*recorded) Start(s spec.StartSpec) (spec.Command, error) {
	return spec.Command{Argv: []string{"recorded", "--session-id", s.SessionID}}, nil
}

func (*recorded) Resume(ref spec.SessionRef, _ spec.StartSpec) (spec.Command, error) {
	return spec.Command{Argv: []string{"recorded", "--resume", ref.ID}}, nil
}

func (r *recorded) StandDown(_ context.Context, _ spec.SessionRef, nonce string) error {
	if r.types {
		r.typed = append(r.typed, "stand down "+nonce)
	}
	return nil
}

func (*recorded) Sessions(context.Context) ([]spec.SessionRead, error) {
	return []spec.SessionRead{
		{Path: "/records/7.json", Record: spec.Session{PID: 7, Status: "idle"}, Source: spec.SourceRecord},
		{Path: "/records/8.json", Err: errors.New("the record could not be read"), Source: spec.SourceRecord},
	}, nil
}

// The recorded runtime meets every promise of the Runtime port.
//
// What it costs when this fails: the suite a second runtime is held to
// refuses a runtime that keeps the port, or lets one through that doesn't.
func TestARecordedRuntimeKeepsThePort(t *testing.T) {
	Runtime(t, func(*testing.T) RuntimeCase {
		r := &recorded{}
		return RuntimeCase{Runtime: r, Ran: func() []string { return r.ran }, Typed: func() []string { return r.typed },
			Session: spec.SessionRef{Runtime: "recorded", ID: "0f1e2d3c-4b5a-4968-8776-655443322110"}}
	})
}
