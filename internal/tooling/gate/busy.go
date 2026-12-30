package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/birdtable/go-proc/load"

	"github.com/birdtable/skein/internal/tooling/gate/gatefile"
)

// busyWindow is one read of the busy CPUs; a member's run is as many of them as fit in it.
const busyWindow = 200 * time.Millisecond

// busyRead reads how many CPUs were busy over window: go-proc's load.Busy, or a test's.
type busyRead func(ctx context.Context, window time.Duration) (load.BusyReading, error)

// logged copies a member's output from in to o and to <to>.log, to being its id in the results
// folder, as tee would, and beside it
// reads how busy the CPUs are until that output ends, which is when the member's command does.
// The mean goes to <to>.busy as busy/CPUs. hatch budget's own sample is taken after the
// command, and a machine that was full while it ran may have a CPU free by then. A system
// that keeps a load average has no such read, and gets no <to>.busy: the average remembers.
func logged(ctx context.Context, to string, in io.Reader, read busyRead, o, e *lines) int {
	f, err := os.Create(to + ".log") //nolint:gosec // a file of the gate's own results folder
	if err != nil {
		e.f("gate log: %v\n", err)
		return 1
	}
	ctx, stop := context.WithCancel(ctx)
	mean := make(chan string, 1)
	go func() { mean <- meanBusy(ctx, read) }()
	_, err = io.Copy(io.MultiWriter(f, o.w), in)
	stop()
	if m := <-mean; m != "" && err == nil {
		err = writeIn(filepath.Dir(to), filepath.Base(to)+".busy", m+"\n")
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		e.f("gate log: %v\n", err)
		return 1
	}
	return 0
}

// meanBusy is the mean of read's windows until ctx ends, as busy/CPUs, and "" where none
// could be read whole.
func meanBusy(ctx context.Context, read busyRead) string {
	var sum float64
	reads, cpus := 0, 0
	for {
		r, err := read(ctx, busyWindow)
		if err != nil {
			break
		}
		sum, reads, cpus = sum+r.Busy, reads+1, r.CPUs
	}
	if reads == 0 {
		return ""
	}
	return fmt.Sprintf("%.1f/%d", sum/float64(reads), cpus)
}

// ownWorkSmall is the kinds of member whose own run leaves most CPUs free, so that a full
// machine while one ran was full of other work. A test, a lint or a build fills the CPUs
// itself and would excuse its own time: hatch's sample after it judges those alone.
func ownWorkSmall() []string { return []string{"scan", "format", "other"} }

// forgive takes back member id's overrun where more than share of the CPUs were busy while it
// ran. It changes the time's verdict alone: the command's own exit stays, so a finding is red
// at any load.
func forgive(c cfg, id, share string, e *lines) int {
	most, err := strconv.ParseFloat(share, 64)
	if err != nil {
		e.f("gate busy: the share %q is not a number\n", share)
		return 2
	}
	text, ok := readIn(c.out, id+".busy")
	if !ok || !resultOf(c.out, id).over {
		return 0
	}
	ms, err := gatefile.Members(c.members)
	if err != nil {
		e.f("gate busy: %v\n", err)
		return 1
	}
	if !slices.ContainsFunc(ms, func(m gatefile.Member) bool { return m.ID == id && slices.Contains(ownWorkSmall(), m.Kind) }) {
		return 0
	}
	b, n, _ := strings.Cut(strings.TrimSpace(text), "/")
	busy, berr := strconv.ParseFloat(b, 64)
	cpus, nerr := strconv.Atoi(n)
	if berr != nil || nerr != nil {
		e.f("gate busy: %s.busy holds %q, not busy/CPUs\n", id, text)
		return 1
	}
	if busy <= most*float64(cpus) {
		return 0
	}
	said, _ := readIn(c.out, id+".budget")
	ls := strings.Split(strings.TrimSpace(said), "\n")
	ls[len(ls)-1] = fmt.Sprintf("budget: %s of %d CPUs busy while %s ran, above %s of them: %s\nexit 0\n", b, cpus, id, share, excused)
	if err := writeIn(c.out, id+".budget", strings.Join(ls, "\n")); err != nil {
		e.f("gate busy: %v\n", err)
		return 1
	}
	return 0
}
