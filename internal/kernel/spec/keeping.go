package spec

import (
	"cmp"
	"fmt"
	"slices"
	"sync"
	"time"
)

// EngineKeepingPath is the socket's read of each fleet's keeping state.
const EngineKeepingPath = "/engine/keeping"

// The two states a listed fleet's worker is kept in.
const (
	// KeepingKept is a worker that runs, or runs again after its pause.
	KeepingKept = "kept"
	// KeepingHeld is a worker that ended too often: it runs again once its fleet is
	// handed over again or the Engine starts again, and no agent queued for it starts
	// until then. It is also one that ended with a write or a launch of it still
	// under way (Keeping.Acting): it runs again once that has ended.
	KeepingHeld = "held"
)

// A Keeping is one listed fleet's keeping state: State is KeepingKept or KeepingHeld,
// Since when it began (a held fleet's, when it was held), Ends how many times
// its worker ended within the Window (a kept fleet's too), and LastRound when
// its last round finished, nil where none is read (R5: unread, never 0).
type Keeping struct {
	Fleet string    `json:"fleet"`
	State string    `json:"state"`
	Since time.Time `json:"since"`
	Ends  int       `json:"ends"`
	// Acting is a held fleet whose last loop ended with a write or a launch of
	// it still under way: its loop runs again by itself once that has ended,
	// and no hand-over brings it sooner.
	Acting    bool       `json:"acting,omitempty"`
	LastRound *time.Time `json:"lastRound,omitempty"`
	// LastUse is when a caller other than the fleet's own worker last had its
	// database, and UsedBy who (the asker's name, "unnamed" where a call gave
	// none); nil and empty where none has since the Engine started.
	LastUse *time.Time `json:"lastUse,omitempty"`
	UsedBy  string     `json:"usedBy,omitempty"`
}

// Say is the one line engine.log gives k's held state, so the log and the
// door's answer carry the same words.
func (k Keeping) Say(why string, window time.Duration) string {
	return fmt.Sprintf("%s's worker ended: %s; held since %s after %d ends in %s, and runs again once its fleet is handed over again or the Engine starts again",
		k.Fleet, why, k.Since.UTC().Format(time.RFC3339), k.Ends, window)
}

// EngineKeeping answers the read of the fleets' keeping states: every fleet
// the Engine was handed and lists, by name. A fleet it was never handed is
// not here.
type EngineKeeping struct {
	Contract int       `json:"contract"`
	Fleets   []Keeping `json:"fleets"`
}

// KeepingBook is where the workers' pool writes each fleet's keeping state
// and the door reads it. The zero value is ready.
type KeepingBook struct {
	// Round, when not nil, is when a fleet's last round finished, the zero
	// time where none has; All reads it as it answers.
	Round func(fleet string) (time.Time, error)
	// Measured, when not nil, is when the world a fleet's watch last kept in
	// the cache was read, an error where none is kept or it can't be read;
	// Measures reads it.
	Measured func(fleet string) (time.Time, error)
	// Forgot, when not nil, is told each fleet Forget drops: one let go, or
	// listed anew, before a worker of it runs again.
	Forgot func(fleet string)
	mu     sync.Mutex
	by     map[string]Keeping
}

// Put records k as its fleet's state.
func (b *KeepingBook) Put(k Keeping) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.by == nil {
		b.by = map[string]Keeping{}
	}
	b.by[k.Fleet] = k
}

// Forget drops fleet's state, for a fleet off the list.
func (b *KeepingBook) Forget(fleet string) {
	b.mu.Lock()
	delete(b.by, fleet)
	b.mu.Unlock()
	if b.Forgot != nil {
		b.Forgot(fleet)
	}
}

// Held is whether fleet's worker is held; false in no book.
func (b *KeepingBook) Held(fleet string) bool {
	if b == nil {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.by[fleet].State == KeepingHeld
}

// All is every state, by fleet name.
func (b *KeepingBook) All() []Keeping {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]Keeping, 0, len(b.by))
	for _, k := range b.by {
		if at, err := b.round(k.Fleet); err == nil && !at.IsZero() {
			k.LastRound = &at
		}
		out = append(out, k)
	}
	slices.SortFunc(out, func(a, c Keeping) int { return cmp.Compare(a.Fleet, c.Fleet) })
	return out
}

// Measures is each listed fleet's measures job as a row: "measures skein",
// LastAt the time of the world its watch last kept, with no queue to count
// and no run it notes the start of, so those are not said. Where none is
// kept, or the time can't be read, the row says so (R5).
func (b *KeepingBook) Measures() []JobState {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]JobState, 0, len(b.by))
	for _, k := range b.by {
		s := JobState{Name: "measures " + k.Fleet}
		switch at, err := b.measured(k.Fleet); {
		case b.Measured == nil:
			s.Unread = "no read of the kept world is wired"
		case err != nil:
			s.Unread = "no world kept: " + err.Error()
		default:
			s.LastAt = &at
		}
		out = append(out, s)
	}
	slices.SortFunc(out, func(a, c JobState) int { return cmp.Compare(a.Name, c.Name) })
	return out
}

func (b *KeepingBook) measured(fleet string) (time.Time, error) {
	if b.Measured == nil {
		return time.Time{}, nil
	}
	return b.Measured(fleet)
}

func (b *KeepingBook) round(fleet string) (time.Time, error) {
	if b.Round == nil {
		return time.Time{}, nil
	}
	return b.Round(fleet)
}
