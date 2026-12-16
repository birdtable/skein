package edges

import (
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// WrapLocker returns a spec.Locker that calls l through r, one edge event
// per lock taken and per lock let go, its target the lock's path, and
// registers machine in Linked: the machine's file lock is the machine
// adapter's. It holds no state of its own and changes no argument and no
// result (7.7 rule 10).
func WrapLocker(l spec.Locker, r *Recorder) spec.Locker {
	_ = Register(machineLink) //nolint:errcheck // the same Link every time, so it cannot be refused
	return lockerEdge{l: l, r: r}
}

type lockerEdge struct {
	l spec.Locker
	r *Recorder
}

// Lock is spec.Locker's Lock, recorded; the Held it gives records its
// Release.
func (w lockerEdge) Lock(path string, wait time.Duration) (held spec.Held, err error) {
	err = w.r.Call("machine", "lock", path, func() (Sent, error) {
		held, err = w.l.Lock(path, wait)
		return Sent{}, err
	})
	if err != nil {
		return nil, err
	}
	return heldEdge{h: held, r: w.r, path: path}, nil
}

type heldEdge struct {
	h    spec.Held
	r    *Recorder
	path string
}

// Release is spec.Held's Release, recorded.
func (w heldEdge) Release() error {
	return w.r.Call("machine", "unlock", w.path, func() (Sent, error) { return Sent{}, w.h.Release() })
}
