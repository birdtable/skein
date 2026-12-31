//go:build cgo

package main

import (
	"errors"
	"reflect"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/databaseclient"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A write that was stored and whose answer was lost is sent again and refused
// as there already, and what is held of its list is dropped all the same.
//
// What it costs when this fails: a notice stays out of what the Engine holds
// until another one is written, so a round asks a person the same thing again
// or never closes it.
func TestAWriteWhoseAnswerWasLostIsReadAtOnce(t *testing.T) {
	t.Parallel()
	a := askedFleet(t)
	a.fleetOf(t, 1)
	ctx, at := t.Context(), time.Date(2026, 1, 3, 3, 4, 5, 0, time.UTC)
	n := spec.Notice{Project: "acme", Ask: "a-lost", Channel: "ntfy", To: "hub", Kind: "ask",
		Agent: "builder-1", Text: "look", State: spec.NoticeHeld, Due: at, Created: at}
	queueAnswers(t, a.db)
	a.sent()
	var lost atomic.Bool
	a.do(func(name string) error {
		if name != "AddNotice" || lost.Swap(true) {
			return nil
		}
		return errors.Join(databaseclient.ErrNoAnswer, a.store.AddNotice(ctx, n)) // stored, and nobody hears of it
	})
	if err := a.db.AddNotice(ctx, n); !errors.Is(err, spec.ErrNoticeExists) {
		t.Fatalf("sent again it came to %v, want %v", err, spec.ErrNoticeExists)
	}
	if got, want := queueAnswers(t, a.db), queueAnswers(t, a.store); !reflect.DeepEqual(got, want) {
		t.Errorf("held %+v\nstored %+v", got, want)
	}
	if sent := a.sent(); !slices.Equal(sent, []string{"AddNotice", "AddNotice", "OpenNotices"}) {
		t.Errorf("sent %v, want the write twice and its list once", sent)
	}
}
