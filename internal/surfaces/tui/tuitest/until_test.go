package tuitest

import (
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// slowScreen is a screen whose frame is right at once, with a read still to
// answer and a timer an hour out.
type slowScreen struct{ read tea.Cmd }

func (s slowScreen) Init() tea.Cmd { return s.read }

// Update starts the timer, on the size.
func (slowScreen) Update(tea.Msg) tea.Cmd {
	return tea.Tick(time.Hour, func(time.Time) tea.Msg { return nil })
}
func (slowScreen) View() string { return "right" }

// Until returns once the reads it started have ended, and waits for no timer.
//
// What it costs when this fails: a read runs on into the next test and meets
// its stand-ins, or every screen test takes as long as the app's refresh.
func TestUntilWaitsForTheReadsAndNotTheTimers(t *testing.T) {
	t.Parallel()
	started, release := make(chan struct{}), make(chan struct{})
	var ended atomic.Bool
	s := slowScreen{read: func() tea.Msg {
		close(started)
		<-release
		ended.Store(true)
		return nil
	}}
	returned := make(chan struct{})
	go func() {
		defer close(returned)
		Until(s, 80, 24, func(string) bool {
			<-started
			time.AfterFunc(100*time.Millisecond, func() { close(release) }) // answers after the frame is right
			return true
		})
	}()
	select {
	case <-returned:
	case <-time.After(untilFor):
		t.Fatal("Until is still running: it waits for the timer")
	}
	if !ended.Load() {
		t.Error("the read was still running when Until returned")
	}
}
