package spec

import (
	"context"
	"fmt"
	"time"
)

// The calls' paths: the time a person last looked at a fleet in the app, put
// and read.
const (
	EngineAppLookPath   = "/app-look"
	EngineAppLookedPath = "/app-looked"
)

// AppLooks holds when a person last looked at each fleet in the app. Only the
// app puts it: a typed command and --json read it at most.
type AppLooks interface {
	// PutAppLook moves project's last look forward to at. An earlier time
	// than the one held changes nothing, so two apps never move it back. A
	// time ahead of the keeper's own clock is held as its now, and gives way
	// to the next look where one is held: a clock once wrong hides nothing.
	PutAppLook(ctx context.Context, project string, at time.Time) error
	// AppLooked is project's last look, the zero time where no one has
	// looked. A record that can't be read is an error, never a first look (R5).
	AppLooked(ctx context.Context, project string) (time.Time, error)
}

// EngineAppLook puts the last look at the fleet Project.
type EngineAppLook struct {
	Contract int       `json:"contract"`
	Project  string    `json:"project"`
	At       time.Time `json:"at"`
}

// EngineAppLookAsk asks for the last look at the fleet Project.
type EngineAppLookAsk struct {
	Contract int    `json:"contract"`
	Project  string `json:"project"`
}

// EngineAppLooked answers it: At is null where no one has looked.
type EngineAppLooked struct {
	Contract int        `json:"contract"`
	At       *time.Time `json:"at"`
}

// CheckAppLook is what a last look lacks to be recorded, nil when nothing.
func CheckAppLook(project string, at time.Time) error {
	if project == "" || at.IsZero() {
		return fmt.Errorf("a last look names a fleet and a time: %q at %v", project, at)
	}
	return nil
}

// An AppLookMove moves Project's last look to At, one message with its
// condition: At is later than the look held, or that one is ahead of the
// database's clock. An At ahead of that clock counts as its now. The database
// checks it and writes in one transaction, or refuses with an
// *AppLookInTheWay and writes nothing.
type AppLookMove struct {
	Project string
	At      time.Time
}

// An AppLookInTheWay is the refusal of an AppLookMove: Held, the look at
// Project the database holds, is as late or later.
type AppLookInTheWay struct {
	Project string
	Held    time.Time
}

func (e *AppLookInTheWay) Error() string {
	return fmt.Sprintf("%s was looked at since, at %s", e.Project, e.Held.UTC().Format(time.RFC3339))
}

// NextAppLook is the look to hold after held, at put at now on the keeper's
// clock, and false where held stands.
func NextAppLook(held, at, now time.Time) (time.Time, bool) {
	if at.After(now) {
		at = now
	}
	return at, at.After(held) || held.After(now)
}

// PutAppLook is AppLooks's.
func (u UnwiredKept) PutAppLook(context.Context, string, time.Time) error { return u.down() }

// AppLooked is AppLooks's.
func (u UnwiredKept) AppLooked(context.Context, string) (time.Time, error) {
	return time.Time{}, u.down()
}
