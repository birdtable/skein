package forgeissues

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Source reads the issues of Repo as work items.
type Source struct {
	// Repo is the forge's repo, owner/name, that `[work] repo` names.
	Repo string
	// List is the repo's issues, open and closed, as the forge lists them
	// in JSON: number, title, state and updatedAt for each.
	List func(ctx context.Context, repo string) ([]byte, error)
	// Now is when a read happens, time.Now where nil.
	Now func() time.Time
	// Ctx bounds a read, context.Background where nil.
	Ctx context.Context //nolint:containedctx // Items' signature is the Tracker's, which takes none
}

// issue is one issue as the forge lists it.
type issue struct {
	Number  int       `json:"number"`
	Title   string    `json:"title"`
	State   string    `json:"state"`
	Updated time.Time `json:"updatedAt"`
}

// Items is the issues updated after cursor, oldest first, and the cursor
// to resume from: the latest updatedAt read, so a repeated cursor returns
// none. An item's external id is repo#number, its title a sha256 digest,
// its state the forge's own word and its external version its updatedAt.
// A listing that fails or does not parse is ErrUnread, and the cursor
// given is handed back, so the next read resumes where this one could not.
func (s *Source) Items(cursor spec.Cursor) ([]spec.WorkItem, spec.Cursor, error) {
	if s.List == nil {
		return nil, cursor, fmt.Errorf("%w: no reader of %s's issues", spec.ErrUnread, s.Repo)
	}
	var after time.Time
	if cursor != "" {
		t, err := time.Parse(time.RFC3339Nano, string(cursor))
		if err != nil {
			return nil, cursor, fmt.Errorf("%w: cursor %q is not a time: %w", spec.ErrUnread, cursor, err)
		}
		after = t
	}
	ctx := s.Ctx
	if ctx == nil {
		ctx = context.Background() //nolint:forbidigo // go.concurrency.1: the Tracker's Items takes no context; a caller bounds it through Ctx
	}
	b, err := s.List(ctx, s.Repo)
	if err != nil {
		return nil, cursor, fmt.Errorf("%w: %s's issues: %w", spec.ErrUnread, s.Repo, err)
	}
	var all []issue
	if err := json.Unmarshal(b, &all); err != nil {
		return nil, cursor, fmt.Errorf("%w: %s's issues do not parse: %w", spec.ErrUnread, s.Repo, err)
	}
	slices.SortStableFunc(all, func(a, b issue) int { return a.Updated.Compare(b.Updated) })
	now := time.Now
	if s.Now != nil {
		now = s.Now
	}
	at, next := now().UTC(), cursor
	var out []spec.WorkItem
	for _, i := range all {
		if !i.Updated.After(after) {
			continue
		}
		v := i.Updated.UTC().Format(time.RFC3339Nano)
		out = append(out, spec.WorkItem{ExternalID: s.Repo + "#" + strconv.Itoa(i.Number), TitleHash: TitleHash(i.Title),
			State: i.State, ExternalVersion: v, ReadAt: at})
		next = spec.Cursor(v)
	}
	return out, next, nil
}

// TitleHash is the digest a work item keeps of its title: sha256 of the
// title's bytes, lowercase hex.
func TitleHash(title string) string {
	sum := sha256.Sum256([]byte(title))
	return hex.EncodeToString(sum[:])
}
