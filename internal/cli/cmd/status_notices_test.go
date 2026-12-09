package cmd

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// status and doctor say the notices to the operator not delivered, from the
// first failure until one is delivered again, and that whether they go is
// unread when the Engine does not answer; a fleet whose notices go says
// nothing of them.
//
// What it costs when this fails: the channel to the operator is down and
// the commands the operator runs say nothing, so every ask and every
// stall waits on a person who was never told.
func TestStatusAndDoctorSayTheNoticesToYouNotDelivered(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineReads
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	first := time.Now().Add(-time.Hour).Truncate(time.Minute)
	failed := spec.Notice{Ask: "a", To: spec.NoticeToOperator, State: spec.NoticeFailed, Failing: first,
		Tried: first.Add(30 * time.Minute), Due: first.Add(90 * time.Minute), Err: "the ntfy channel answered 502 Bad Gateway"}
	reads := engineReads{notices: []spec.Notice{failed}}
	swap(t, &EngineReads, func(string) spec.EngineReads { return reads })
	if _, err := Engine.List(envDirs(t).State).Hand(t.Context(), spec.Fleet{Name: "acme", File: realOf(t, p.file)}); err != nil {
		t.Fatal(err)
	}
	hm := func(at time.Time) string { return at.In(time.Local).Format("15:04") }
	says := func(what string) (status, doctor string) {
		t.Helper()
		r, code := ReadStatus(t.Context(), envDirs(t), p.file)
		if code != 0 {
			t.Fatalf("%s: status ended %d", what, code)
		}
		return r.Notices, strings.Join(ReadDoctor(context.Background(), time.Now, p.file).Warnings, "\n")
	}

	status, doctor := says("a notice failing")
	line := "1 notice to you not delivered since " + hm(first) + ": the last try, at " + hm(first.Add(30*time.Minute)) + ", failed: the ntfy channel answered 502 Bad Gateway"
	if want := line + "; the next is at " + hm(first.Add(90*time.Minute)); status != want {
		t.Errorf("status says %q, want %q", status, want)
	}
	if want := line + "; skein tries each again, the next at " + hm(first.Add(90*time.Minute)); !strings.Contains(doctor, want) {
		t.Errorf("doctor's warnings lack %q:\n%s", want, doctor)
	}

	reads.notices = append(reads.notices, spec.Notice{Ask: "b", To: spec.NoticeToOperator, State: spec.NoticeSent, Sent: first.Add(40 * time.Minute)})
	if status, doctor := says("one delivered since"); status != "" || strings.Contains(doctor, "not delivered") {
		t.Errorf("a notice delivered again still says %q, doctor %q", status, doctor)
	}

	reads.err = spec.ErrEngineDown
	if status, doctor := says("an Engine that does not answer"); !strings.HasPrefix(status, "whether notices reach you is unread: skein-engine did not answer") ||
		!strings.Contains(doctor, "whether notices reach you is unread") {
		t.Errorf("an Engine down: status %q, doctor %q", status, doctor)
	}
}
