//go:build cgo

package store

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A fleet's hosts are one row a machine: a machine said again is written
// over, read back by machine, and a host the record would not keep is
// refused before anything is written.
//
// What it costs when this fails: the Orchestrator talks to a machine at a
// protocol or over a link it no longer has, or counts a machine twice.
func TestAFleetsHostsAreOneRowAMachine(t *testing.T) {
	t.Parallel()
	w, ctx, at := fleetWriter(t), t.Context(), at0(t)
	box := spec.FleetHost{Project: "acme", Machine: "box", Role: spec.RoleOrchestrates, SkeinVersion: "v0.3.0", Protocol: 1, Link: spec.LinkTailnet, LastSeen: at}
	other := spec.FleetHost{Project: "acme", Machine: "other", Role: spec.RoleHosts, SkeinVersion: "v0.3.0", Protocol: 1, Link: spec.LinkSSH, LastSeen: at}
	later := box
	later.SkeinVersion, later.LastSeen = "v0.3.1", at.Add(time.Minute)
	for _, h := range []spec.FleetHost{other, box, later} {
		if err := w.PutFleetHost(ctx, h); err != nil {
			t.Fatal(err)
		}
	}
	bad := other
	bad.Link = "carrier pigeon"
	if err := w.PutFleetHost(ctx, bad); !errors.Is(err, spec.ErrRefusedRow) {
		t.Errorf("a host reached by carrier pigeon: %v, want ErrRefusedRow", err)
	}
	got, err := w.FleetHosts(ctx, "acme")
	if err != nil || len(got) != 2 || got[0] != later || got[1] != other {
		t.Errorf("acme's hosts are %+v (%v), want %+v and %+v", got, err, later, other)
	}
}

// A message's routes are kept until each is delivered: a route said again
// is written over, a delivered one is no longer undelivered, and those left
// come back the first to try first, a route with no time before them.
//
// What it costs when this fails: a message for another machine is tried
// again after it arrived, or waits behind one that is not due.
func TestAMessagesRoutesAreUndeliveredUntilDelivered(t *testing.T) {
	t.Parallel()
	w, ctx, at := fleetWriter(t), t.Context(), at0(t)
	for _, d := range []spec.MessageRoute{
		{Project: "acme", ActionID: "a1", ToAgent: "hub", ToMachine: "other", State: spec.DeliveryWaiting, Attempts: 1, NextTry: at.Add(time.Minute)},
		{Project: "acme", ActionID: "a1", ToAgent: "builder-2", State: spec.DeliveryHeld},
		{Project: "acme", ActionID: "a2", ToAgent: "hub", ToMachine: "box", State: spec.DeliveryWaiting},
		{Project: "acme", ActionID: "a2", ToAgent: "hub", ToMachine: "box", State: spec.DeliveryDelivered, Attempts: 1},
	} {
		if err := w.PutDelivery(ctx, d); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.PutDelivery(ctx, spec.MessageRoute{Project: "acme", ActionID: "a3", ToAgent: "hub", State: "lost"}); !errors.Is(err, spec.ErrRefusedRow) {
		t.Errorf("a lost route: %v, want ErrRefusedRow", err)
	}
	got, err := w.Undelivered(ctx, "acme")
	var said []string
	for _, d := range got {
		next := "never"
		if !d.NextTry.IsZero() {
			next = d.NextTry.Sub(at).String()
		}
		said = append(said, fmt.Sprintf("%s>%s@%s %s %d %s", d.ActionID, d.ToAgent, d.ToMachine, d.State, d.Attempts, next))
	}
	if want := "a1>builder-2@ held 0 never; a1>hub@other waiting 1 1m0s"; err != nil || strings.Join(said, "; ") != want {
		t.Errorf("acme's undelivered are %q (%v), want %q", strings.Join(said, "; "), err, want)
	}
}

// A message for another machine's agent waits in the outbox until the
// Orchestrator has it: held once whatever repeats it, read back the oldest
// first with its receiver's machine, thread and ticket, and gone once sent;
// a sent message that is not there is no error.
//
// What it costs when this fails: a note for an agent on another machine is
// lost while the link is down, or arrives twice.
func TestAMessageWaitsInTheOutboxUntilSent(t *testing.T) {
	t.Parallel()
	w, ctx, at := fleetWriter(t), t.Context(), at0(t)
	first := spec.HostMessage{ID: "m1", Project: "acme", From: "hub", To: "builder-2", Text: "rebase on main", At: at, Thread: "acme/shop#7", Ticket: "acme/shop#7"}
	second := spec.HostMessage{ID: "m2", Project: "acme", From: "hub", To: "tidy", Text: "stand down", At: at.Add(-time.Minute)}
	again := first
	again.Text = "a repeat"
	for _, m := range []spec.HostMessage{first, second, again} {
		if err := w.HoldMessage(ctx, m, "other"); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.HoldMessage(ctx, spec.HostMessage{ID: "m3", Project: "acme", From: "hub", To: "tidy", At: at}, ""); !errors.Is(err, spec.ErrRefusedRow) {
		t.Errorf("a message held for no machine: %v, want ErrRefusedRow", err)
	}
	read := func() string {
		t.Helper()
		got, err := w.HeldMessages(ctx, "acme")
		if err != nil {
			t.Fatal(err)
		}
		var said []string
		for _, m := range got {
			said = append(said, fmt.Sprintf("%s %s>%s@%s %q %s %s %s", m.ID, m.From, m.To, m.ToMachine, m.Text, m.Thread, m.Ticket, m.At.Format("15:04")))
		}
		return strings.Join(said, "; ")
	}
	if got, want := read(), `m2 hub>tidy@other "stand down"   05:59; m1 hub>builder-2@other "rebase on main" acme/shop#7 acme/shop#7 06:00`; got != want {
		t.Errorf("the outbox holds\n%s\nwant\n%s", got, want)
	}
	for _, id := range []string{"m2", "m2", "never"} {
		if err := w.SentMessage(ctx, "acme", id); err != nil {
			t.Fatal(err)
		}
	}
	if got, want := read(), `m1 hub>builder-2@other "rebase on main" acme/shop#7 acme/shop#7 06:00`; got != want {
		t.Errorf("the outbox holds %s after m2 was sent, want %s", got, want)
	}
}
