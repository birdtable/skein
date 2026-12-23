package jobs

// skein job's wait on the disk floor: a heavy run starts only while
// the volume skein's state folder is on has machine.toml's [disk] available
// free, as a start does.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/kernel/paths"
	kspec "github.com/birdtable/skein/internal/kernel/spec"
	"github.com/dustin/go-humanize"
)

// diskEvery is how often a wait below the floor reads the disk again.
const diskEvery = 30 * time.Second

// Floor is the disk floor of d's machine, as AcquireClocked asks it: ""
// while a run may start, else why it waits. What can't be read lets the run
// go, said once on w (R9).
func Floor(d paths.Dirs, w io.Writer) func() string {
	told := false
	return func() string {
		why, err := belowFloor(d)
		if err != nil && !told {
			told = true
			_, _ = fmt.Fprintf(w, "skein: the disk floor was not checked: %v\n", err) //nolint:errcheck // a stderr that fails has no one to tell
		}
		if why != "" {
			why += "; skein prune lists what may go"
		}
		return why
	}
}

// BelowFloor is why a start or a run waits on d's disk floor now, "" where
// none would, and an error where the disk or machine.toml can't be read.
func BelowFloor(d paths.Dirs) (string, error) { return belowFloor(d) }

func belowFloor(d paths.Dirs) (string, error) {
	if d.State == "" {
		return "", errNoState
	}
	p, err := d.MachineFile()
	if err != nil {
		return "", err
	}
	c, err := rostertree.ReadMachine(p)
	if err != nil && !errors.Is(err, kspec.ErrNoMachineFile) {
		return "", err
	}
	l := c.DiskLimits()
	if l == nil {
		return "", nil
	}
	if !l.Available.OK {
		return "", fmt.Errorf("[disk] available %q is not a size", l.Available.Text)
	}
	m, err := kspec.WiredJobMachine()
	if err != nil {
		return "", err
	}
	r := m.Disk(d.State)
	if r.Free == nil {
		return "", errors.New(r.Unread)
	}
	return short(*r.Free, l.Available.Bytes, r.Path, l.Available.Text), nil
}

// short is why a run waits with free bytes on path, "" at the floor or over.
func short(free, floor int64, path, text string) string {
	if free >= floor {
		return ""
	}
	return fmt.Sprintf("disk below floor: %s free on %s, under the floor of %s", humanize.IBytes(uint64(max(free, 0))), path, text)
}

// awaitDisk returns once below says nothing, calling wait with its first
// reason, or when ctx ends.
func awaitDisk(ctx context.Context, below func() string, wait func(string)) error {
	for why := below(); why != ""; why = below() {
		if wait != nil {
			wait(why)
			wait = nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("%s: %w", why, ctx.Err())
		case <-time.After(diskEvery):
		}
	}
	return nil
}

// DiskWaitBegan is when the latest run still waiting on the disk floor
// began to wait, any project's, from its place in DiskQueue: zero where
// none waits. The Engine's prune runs for a wait that began after its last prune.
func DiskWaitBegan(d paths.Dirs) (time.Time, error) {
	dir, err := Dir(d, DiskQueue)
	if err != nil {
		return time.Time{}, err
	}
	st, err := Read(dir, DiskPlaces)
	if err != nil {
		return time.Time{}, err
	}
	var latest time.Time
	for _, h := range st.Holders {
		if h.Since.After(latest) {
			latest = h.Since
		}
	}
	return latest, nil
}
