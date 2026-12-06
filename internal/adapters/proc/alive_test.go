package proc

import (
	"errors"
	"os"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A pid taken by another process after the session ended is not the session:
// the start time has to match too.
func TestAPidIsAliveOnlyWithTheSameStartTime(t *testing.T) {
	was := StartOf
	t.Cleanup(func() { StartOf = was })
	StartOf = func(pid int) (string, error) {
		switch pid {
		case 1:
			return "Sat Oct 17 16:55:43 2026", nil
		case 2:
			return "", ErrGone
		}
		return "", errors.New("ps: permission denied")
	}
	cases := []struct {
		pid   int
		start string
		want  spec.Tri
	}{
		{1, "Sat Oct 17  16:55:43 2026", spec.Yes},
		{1, "Sun Oct 18 09:00:00 2026", spec.No},
		{1, "", spec.Yes},
		{2, "Sat Oct 17 16:55:43 2026", spec.No},
		{3, "Sat Oct 17 16:55:43 2026", spec.Unread},
	}
	for _, c := range cases {
		if got := Alive(c.pid, c.start); got != c.want {
			t.Errorf("pid %d at %q: %v, want %v", c.pid, c.start, got, c.want)
		}
	}
}

// Against the machine itself: this test's own process is alive, and a pid
// far past any the system hands out is not.
func TestTheMachinesOwnAnswer(t *testing.T) {
	if got := Alive(os.Getpid(), ""); got != spec.Yes {
		t.Errorf("this process: %v", got)
	}
	start, err := StartOf(os.Getpid())
	if err != nil || start == "" {
		t.Fatalf("could not read this process's start: %q %v", start, err)
	}
	if got := Alive(os.Getpid(), start); got != spec.Yes {
		t.Errorf("this process with its own start: %v", got)
	}
	if got := Alive(99_999_999, start); got != spec.No {
		t.Errorf("a pid nobody has: %v", got)
	}
}

// Claude writes procStart in UTC. Read in the machine's own zone, every live
// session east or west of Greenwich would look like a reused pid.
func TestTheStartTimeIsReadInUTC(t *testing.T) {
	t.Setenv("TZ", "Asia/Kathmandu") // +05:45, so no zone is mistaken for UTC by luck
	got, err := StartOf(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("TZ", "UTC")
	want, err := StartOf(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("read %q in another zone, %q in UTC", got, want)
	}
}
