package github

// Many tickets in one read, and an answer every process shares:
// each skein send is a process of its own, and a sweep read every held
// note's ticket with a gh call of its own, so a send cost a call a note and
// the shared API budget ran out. A sweep now asks once, by GraphQL with an
// alias a ticket, and the answer is kept for sharedFor in a file under
// skein's state folder that the next send reads first.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/go-files/write"

	"github.com/birdtable/skein/internal/kernel/tickets"
)

// sharedFor is how long an answer is kept, in this process and in the file:
// a held note's sweep needs a ticket's state to the minute, not the second.
const sharedFor = tickets.KeptFor

// sharedFile is the cache's file in skein's state folder.
const sharedFile = "tickets.json"

var _ tickets.Many = Reader{}

// States is tickets.Many's: each ticket's state, as State says it.
func (r Reader) States(ctx context.Context, list []string) (map[string]string, error) {
	got, err := r.ReadMany(ctx, list)
	out := make(map[string]string, len(got))
	for t, s := range got {
		out[t] = s.String()
	}
	return out, err
}

type shared struct {
	At    time.Time `json:"at"`
	State State     `json:"state"`
}

// ReadMany is the state of each ticket in list: from this process's cache,
// then the shared file, and the rest in one gh call. A ticket it could not
// read is left out, and why is the error.
func (r Reader) ReadMany(ctx context.Context, list []string) (map[string]State, error) {
	now := time.Now()
	out := map[string]State{}
	file := loadShared(r.sharedPath())
	var want []string
	var bad []string
	for _, t := range list {
		_, seen := out[t]
		switch {
		case seen || slices.Contains(want, t):
		case ticketRef.FindStringSubmatch(t) == nil:
			bad = append(bad, t)
		default:
			mu.Lock()
			c, ok := cache[t]
			mu.Unlock()
			if e, inFile := file[t]; !ok && inFile && !e.At.After(now) {
				c, ok = cached{at: e.At, s: e.State}, true
			}
			if ok && now.Sub(c.at) < sharedFor {
				out[t] = c.s
				continue
			}
			want = append(want, t)
		}
	}
	var err error
	if len(bad) > 0 {
		err = fmt.Errorf("%q is not a ticket like owner/repo#123", bad[0])
	}
	if len(want) == 0 {
		return out, err
	}
	got, gerr := graphql(r.within(ctx), want)
	if gerr != nil {
		return out, errors.Join(err, gerr)
	}
	mu.Lock()
	for t, s := range got {
		cache[t] = cached{at: now, s: s}
		out[t] = s
	}
	mu.Unlock()
	saveShared(r.sharedPath(), got, now)
	for _, t := range want {
		if _, ok := got[t]; !ok {
			err = errors.Join(err, fmt.Errorf("gh answered for %s with no state", t))
		}
	}
	return out, err
}

// graphql reads want in one gh api graphql call, an alias a ticket. A
// pull request's MERGED is closed, as the issues route said it.
func graphql(ctx context.Context, want []string) (map[string]State, error) {
	var q strings.Builder
	for i, t := range want {
		m := ticketRef.FindStringSubmatch(t)
		fmt.Fprintf(&q, " t%d: repository(owner: %q, name: %q) { issueOrPullRequest(number: %s) {"+
			" ... on Issue { state milestone { title } } ... on PullRequest { state milestone { title } } } }", i, m[1], m[2], m[3])
	}
	what := want[0]
	if len(want) > 1 {
		what = fmt.Sprintf("%d tickets", len(want))
	}
	b, err := run(ctx, what, "api", "graphql", "-f", "query=query {"+q.String()+" }")
	if err != nil {
		return nil, err
	}
	var v struct {
		Data map[string]*struct {
			Item *struct {
				State     string `json:"state"`
				Milestone *struct {
					Title string `json:"title"`
				} `json:"milestone"`
			} `json:"issueOrPullRequest"`
		} `json:"data"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return nil, fmt.Errorf("gh answered for %s with no state: %w", what, err)
	}
	out := map[string]State{}
	for i, t := range want {
		r := v.Data[fmt.Sprintf("t%d", i)]
		if r == nil || r.Item == nil || r.Item.State == "" {
			continue
		}
		s := State{Closed: !strings.EqualFold(r.Item.State, "open")}
		if r.Item.Milestone != nil {
			s.Milestone = r.Item.Milestone.Title
		}
		out[t] = s
	}
	return out, nil
}

// sharedPath is the cache file, "" where the Reader names no state folder.
func (r Reader) sharedPath() string {
	if r.StateDir == "" {
		return ""
	}
	return filepath.Join(r.StateDir, sharedFile)
}

// loadShared is the file's answers; a file missing or torn is none.
func loadShared(p string) map[string]shared {
	if p == "" {
		return nil
	}
	b, err := os.ReadFile(p) //nolint:gosec // skein's own state file
	if err != nil {
		return nil
	}
	var m map[string]shared
	if json.Unmarshal(b, &m) != nil {
		return nil
	}
	return m
}

// saveShared adds got to the file, read at, dropping what is past sharedFor,
// replaced whole so a reader never meets half a file. A write that fails
// costs the next send a call, and is not said.
func saveShared(p string, got map[string]State, at time.Time) {
	if p == "" || len(got) == 0 {
		return
	}
	m := loadShared(p)
	if m == nil {
		m = map[string]shared{}
	}
	for t, e := range m {
		if at.Sub(e.At) >= sharedFor {
			delete(m, t)
		}
	}
	for t, s := range got {
		m[t] = shared{At: at, State: s}
	}
	b, err := json.Marshal(m)
	if err != nil || os.MkdirAll(filepath.Dir(p), 0o700) != nil {
		return
	}
	_ = write.File(p, b, write.Mode(0o600)) //nolint:errcheck // the next send reads gh
}
