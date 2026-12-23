// Package forgelimit is the forge's shared limit, once it said that the
// login's calls are used up: until when, kept in skein's state folder, a
// file a resource (GitHub's core and graphql are counted apart). The forge
// starts no call before that time, whichever of skein's processes asks, and
// status and doctor say it. A mark that does not read is none (R9: it fails
// open, and the forge refuses the call itself).
package forgelimit

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/birdtable/go-files/write"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// Core is the resource of the forge's plain calls, and GraphQL that of its
// queries.
const (
	Core    = "core"
	GraphQL = "graphql"
	// Creates is what a login makes, comments, issues and pull requests, which the
	// forge limits apart from both.
	Creates = "creates"
)

// Longest is how far off a reset is believed: the forge counts by the hour,
// so one further off is a clock or a header that is wrong.
const Longest = time.Hour + 5*time.Minute

// prefix starts the name of a resource's file.
const prefix = "forge-limit-"

var resourceName = regexp.MustCompile(`^[a-z][a-z_]{0,39}$`)

// UsedUp is a call not made, or refused, since the resource's calls are
// used up until Until.
type UsedUp struct {
	Resource string
	Until    time.Time
}

func (u *UsedUp) Error() string { return Said(u.Until) }

// Said is the limit in words.
func Said(until time.Time) string {
	return fmt.Sprintf("GitHub's limit for this login is used up, and skein asks nothing more of it until %s", until.UTC().Format("15:04:05Z"))
}

type askingKey struct{}

// Asking is ctx whose every call of the forge asks ask first, as it is about
// to start: an error of ask's is that call's, and it is not made.
func Asking(ctx context.Context, ask func(context.Context) error) context.Context {
	return context.WithValue(ctx, askingKey{}, ask)
}

// Ask is what a call of the forge asks as it starts: nil where it may.
func Ask(ctx context.Context) error {
	if ask, ok := ctx.Value(askingKey{}).(func(context.Context) error); ok {
		return ask(ctx)
	}
	return nil
}

// file is resource's mark under state, "" where there is none to keep.
func file(state, resource string) string {
	if state == "" || !resourceName.MatchString(resource) {
		return ""
	}
	return filepath.Join(state, paths.MachineScope, prefix+resource)
}

// Hold keeps that resource is used up until until, Longest from now at most.
func Hold(state, resource string, now, until time.Time) error {
	p := file(state, resource)
	if p == "" {
		return errors.New("no state folder to keep the forge's limit in")
	}
	if last := now.Add(Longest); until.After(last) {
		until = last
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	return write.File(p, []byte(until.UTC().Format(time.RFC3339)+"\n"), write.Mode(0o600))
}

// Until is when resource can be asked again, false where it can be now.
func Until(state, resource string, now time.Time) (time.Time, bool) {
	p := file(state, resource)
	if p == "" {
		return time.Time{}, false
	}
	b, err := os.ReadFile(p) //nolint:gosec // skein's own state file
	if err != nil {
		return time.Time{}, false
	}
	at, err := time.Parse(time.RFC3339, strings.TrimSpace(string(b)))
	if err != nil || !at.After(now) || at.After(now.Add(Longest)) {
		return time.Time{}, false
	}
	return at, true
}

// Line is the limit as status and doctor say it at now, "" while skein may
// ask: the later of the two resources' resets.
func Line(state string, now time.Time) string {
	var last time.Time
	for _, r := range []string{Core, GraphQL} {
		if at, held := Until(state, r, now); held && at.After(last) {
			last = at
		}
	}
	if last.IsZero() {
		return ""
	}
	return Said(last)
}
