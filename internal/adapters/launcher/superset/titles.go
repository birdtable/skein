package superset

// The titles of Superset's terminals, for the view's OUTSIDE list (#306): a
// session skein did not start may run in a Superset terminal, whose title is
// the one description of it the session list does not carry.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// TitlesTTL is how long Titles keeps an answer. One `superset snapshot` is
// every workspace and terminal on the machine, so the view asks it at most
// this often, however many pages are open and whether it answered or not.
const TitlesTTL = 15 * time.Second

// Titles reads the title of each Superset terminal, behind a cache.
type Titles struct {
	Run spec.Runner
	TTL time.Duration
	Now func() time.Time

	mu  sync.Mutex
	at  time.Time
	ok  bool
	v   map[string]string
	err error
}

// Get is the terminals' titles by session name, or why they could not be
// read. A title Superset draws as "◑ hub" is the session "hub": a leading
// mark and a space are taken off the name and kept in the title.
func (t *Titles) Get(ctx context.Context) (map[string]string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := time.Now
	if t.Now != nil {
		now = t.Now
	}
	if t.ok && now().Sub(t.at) < t.TTL {
		return t.v, t.err
	}
	t.v, t.err = terminalTitles(ctx, t.Run)
	t.at, t.ok = now(), true
	return t.v, t.err
}

// terminalTitles is superset snapshot's terminal titles, by the name each
// one shows after its mark. Two terminals of one name are left out: the
// title would be a guess at whose it is.
func terminalTitles(ctx context.Context, run spec.Runner) (map[string]string, error) {
	out, err := run(ctx, []string{supersetProgram, "snapshot", "--json"})
	if err != nil {
		return nil, err
	}
	var snap struct {
		Workspaces []struct {
			Terminals []struct {
				Title string `json:"title"`
			} `json:"terminals"`
		} `json:"workspaces"`
	}
	if err := json.Unmarshal(out, &snap); err != nil {
		return nil, fmt.Errorf("reading superset's snapshot: %w", err)
	}
	titles := map[string]string{}
	twice := map[string]bool{}
	for _, w := range snap.Workspaces {
		for _, term := range w.Terminals {
			name := nameOfTitle(term.Title)
			if name == "" {
				continue
			}
			if _, dup := titles[name]; dup {
				twice[name] = true
			}
			titles[name] = term.Title
		}
	}
	for name := range twice {
		delete(titles, name)
	}
	return titles, nil
}

// nameOfTitle is a terminal's title without the mark Superset draws before
// it: "◑ hub" is "hub".
func nameOfTitle(title string) string {
	title = strings.TrimSpace(title)
	if first, rest, ok := strings.Cut(title, " "); ok && first != "" && !strings.ContainsFunc(first, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) {
		return strings.TrimSpace(rest)
	}
	return title
}
