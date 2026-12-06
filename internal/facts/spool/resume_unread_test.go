package spool

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

// A read of the index that fails is unread, never "the
// day is not held". The held check returns the read's error, and a feed of
// the day returns it and notes nothing, so nothing is read again from
// offset 0; with the read whole again, the same day is held and fed.
//
// What it costs when this fails: an index read that times out under load
// reads as an index that is behind, status says the hook events are not
// read to their end, and the day is parsed from its first byte.
func TestAFailedResumeReadIsUnread(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, day0.Format(time.DateOnly)+".jsonl"), line(t, TurnStart, "s1", 1, nil))
	failed := errors.New("context deadline exceeded (the read's 2s deadline passed)")
	s := newStore()
	s.err = failed
	since := day0.Add(-24 * time.Hour)

	ok, n, err := AtEnd(context.Background(), s, dir, since)
	if !errors.Is(err, failed) || ok || n != 1 {
		t.Errorf("the held check over a failed read: at end %v, %d days, %v; want the read's error", ok, n, err)
	}
	if err := Feed(context.Background(), s, dir, since); !errors.Is(err, failed) {
		t.Errorf("a feed over a failed read: %v, want the read's error", err)
	}
	if s.notes != 0 || len(s.events) != 0 {
		t.Errorf("a feed over a failed read read the day again from 0: %d notes, %d events", s.notes, len(s.events))
	}

	s.err = nil
	fed(t, s, dir)
	if ok, _, err := AtEnd(context.Background(), s, dir, since); !ok || err != nil || s.notes != 1 {
		t.Errorf("the read whole again: at end %v, %v, %d notes", ok, err, s.notes)
	}
}
