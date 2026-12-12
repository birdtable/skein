package watch

import (
	"testing"
	"time"
)

func leadOf(agent string) (string, string, bool, bool) {
	if agent == "ghost" {
		return "", "", false, false
	}
	return agent, "lead", false, true
}

func busy(used time.Duration, inJob bool) []SeatProc {
	return []SeatProc{{PID: 7, Start: "s", Name: "go", Used: used, UsedRead: true, InJob: inJob}}
}

func TestCPUOutsideJobTellsOnceAStretchHoldsForItsMinutes(t *testing.T) {
	t.Parallel()
	var w CPUWatch
	lim := CPULimit{Cores: 3, Minutes: 2}
	t0 := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	var got []Finding
	for i := range 5 { // 4 cores, a minute a round
		got = w.Observe(t0.Add(time.Duration(i)*time.Minute), []Seat{{Agent: "b", Procs: busy(time.Duration(i)*4*time.Minute, false)}}, lim, leadOf)
		if i < 2 && len(got) != 0 {
			t.Fatalf("round %d told before %d minutes: %v", i, lim.Minutes, got)
		}
	}
	if len(got) != 1 || got[0].Kind != CPUOutsideJob || got[0].Lead != "lead" || !got[0].Since.Equal(t0) {
		t.Fatalf("findings = %+v, want one dated at the stretch's start", got)
	}
}

func TestCPUOutsideJobIgnoresAJobsProcessesAndTheFirstRead(t *testing.T) {
	t.Parallel()
	var w CPUWatch
	lim := CPULimit{Cores: 1, Minutes: 1}
	t0 := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	// the first read holds hours of CPU from before skein looked
	if got := w.Observe(t0, []Seat{{Agent: "b", Procs: busy(5*time.Hour, false)}}, lim, leadOf); len(got) != 0 {
		t.Fatalf("first read told: %v", got)
	}
	for i := 1; i <= 4; i++ {
		used := 5*time.Hour + time.Duration(i)*8*time.Minute
		if got := w.Observe(t0.Add(time.Duration(i)*time.Minute), []Seat{{Agent: "b", Procs: busy(used, true)}}, lim, leadOf); len(got) != 0 {
			t.Fatalf("a job's CPU was told: %v", got)
		}
	}
	spent := w.Take()["b"]
	if spent.Outside != 0 || spent.Total != 4*8*60 {
		t.Fatalf("spent = %+v, want 1920 s in all and none outside", spent)
	}
	if again := w.Take(); len(again) != 0 {
		t.Fatalf("Take counted again: %v", again)
	}
}

func TestCPUOutsideJobUnreadIsNeitherLowNorHigh(t *testing.T) {
	t.Parallel()
	var w CPUWatch
	lim := CPULimit{Cores: 1, Minutes: 1}
	t0 := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	w.Observe(t0, []Seat{{Agent: "b", Procs: busy(0, false)}}, lim, leadOf)
	w.Observe(t0.Add(time.Minute), []Seat{{Agent: "b", Procs: busy(2*time.Minute, false)}}, lim, leadOf)
	unread := []Seat{{Agent: "b", Unread: "the table was not read"}}
	if got := w.Observe(t0.Add(2*time.Minute), unread, lim, leadOf); len(got) != 0 {
		t.Fatalf("an unread round told: %v", got)
	}
	if s := w.Take()["b"]; s.Outside != 120 {
		t.Fatalf("spent = %+v, want the 120 s read and no made-up figure", s)
	}
}

func TestCPUOutsideJobEpisodeEndsWhenTheSeatQuietsAndAnUnnamedSeatIsNotTold(t *testing.T) {
	t.Parallel()
	var w CPUWatch
	lim := CPULimit{Cores: 1, Minutes: 1}
	t0 := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	step := func(i int, used time.Duration) []Finding {
		return w.Observe(t0.Add(time.Duration(i)*time.Minute), []Seat{{Agent: "b", Procs: busy(used, false)}, {Agent: "ghost", Procs: busy(used, false)}}, lim, leadOf)
	}
	step(0, 0)
	step(1, 3*time.Minute)
	if got := step(2, 6*time.Minute); len(got) != 1 {
		t.Fatalf("findings = %v, want b's only", got)
	}
	step(3, 6*time.Minute) // quiet
	step(4, 9*time.Minute)
	got := step(5, 12*time.Minute)
	if len(got) != 1 || !got[0].Since.Equal(t0.Add(3*time.Minute)) {
		t.Fatalf("second episode = %+v, want one dated where it began again", got)
	}
}
