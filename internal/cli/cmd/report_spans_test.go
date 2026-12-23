package cmd

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// engineReport is an EngineReport that answers what the test sets.
type engineReport struct {
	agents []spec.ReportAgent
	err    error
}

func (e engineReport) Report(context.Context, spec.ReportAsk) ([]spec.ReportAgent, error) {
	return e.agents, e.err
}

// The report takes every agent's tokens and sessions from the Engine's rows,
// and with no answer from the Engine says the tokens are unread, never 0
// (R5): each agent is named unread, and why is under Not read.
//
// What it costs when this fails: a night the Engine was down reads as a
// night no agent spent a token.
func TestReportTokensUnreadWithoutEngine(t *testing.T) { //nolint:paralleltest // serial: it wires the build's Engine report
	now := time.Now()
	fleetAt(t, now)
	db, err := envDirs(t).FleetDatabase("acme")
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(os.MkdirAll(filepath.Dir(db), 0o700), os.WriteFile(db, nil, 0o600)); err != nil {
		t.Fatal(err)
	}
	swap(t, &reportNow, func() time.Time { return now })
	run := func() string {
		t.Helper()
		out, code := capture(t, func() int {
			return MorningReport(envDirs(t), ReportOptions{File: "../../app/rostertree/testdata/acme.toml", Since: "12h"})
		})
		if code != 0 {
			t.Fatalf("exit %d\n%s", code, out)
		}
		return out
	}

	swap(t, &EngineReport, func(string) spec.EngineReport { return engineReport{err: spec.ErrEngineDown} })
	says(t, "the report with the Engine down", run(), "(tokens unread: hub", "sessions, tokens and wakes: the Engine's rows were not read: ", "## Sessions and wakes per agent\n\nNot read")

	swap(t, &EngineReport, func(string) spec.EngineReport {
		return engineReport{agents: []spec.ReportAgent{{Agent: "hub", Input: 1200, Output: 30, CacheRead: 45000, CacheWrite: 600, Notes: 3,
			Sessions: []spec.ReportSession{{ID: "s1", Started: now.Add(-11 * time.Hour)}, {ID: "s2", Started: now.Add(-2 * time.Hour), Woke: true}}}}}
	})
	says(t, "the report with the Engine up", run(), "| hub | 2 | 3 | 1 | 3.0 |", "45,000")
}
