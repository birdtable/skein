package main

import (
	"context"
	"errors"
	"time"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/app/hookask"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/facts/marks"
	"github.com/birdtable/skein/internal/facts/unsent"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// waiting is the wait at a stop for the session e is, over skein's state
// folder and the Engine's held read, with no Look: hookask has skein do
// that. Its first look starts skein only where a stand-down waits to be
// told: a note already held answers the first read at once.
func waiting(state string, e hookask.Env) hookask.Waiting {
	d := paths.Dirs{State: state}
	rows := inbox.Rows{Machine: unsent.LocalMachine, Now: time.Now, Hook: true,
		Open: func(state, _ string) (spec.InboxRows, error) { return engineclient.AtSocket(state), nil }}
	return hookask.Waiting{
		Clock: hookask.WaitClock{
			Ended: proc.SessionEnded(e.PID),
			Hold: func(ctx context.Context, after int, wait time.Duration) (int, error) {
				return rows.NoteWithin(ctx, d, e.Project, e.Agent, after, wait)
			},
		},
		Claim:  func(who string) error { return inbox.ClaimWait(d, e.Project, e.Agent, who) },
		Held:   func(who string) bool { return inbox.WaitHeld(d, e.Project, e.Agent, who) },
		Stamps: func() string { return stamps(d, rows, e) },
		First:  standDownWaits(d, e),
	}
}

// stamps is the size and time of each file the session is woken by: its
// inbox's wake file and its stand-down.
func stamps(d paths.Dirs, rows inbox.Rows, e hookask.Env) string {
	var files []string
	if p, err := rows.Watched(d, e.Project, e.Agent); err == nil {
		files = append(files, p)
	}
	if p, err := marks.Path(d, e.Project, e.Agent); err == nil {
		files = append(files, p)
	}
	return inbox.Stamp(files...)
}

// standDownWaits is whether the agent has a stand-down no session was told
// of, or one that can't be read, which is skein's to judge.
func standDownWaits(d paths.Dirs, e hookask.Env) bool {
	r, err := marks.Read(d, e.Project, e.Agent)
	if err != nil {
		return !errors.Is(err, marks.ErrNone)
	}
	return !marks.Delivered(d, e.Project, e.Agent, r)
}
