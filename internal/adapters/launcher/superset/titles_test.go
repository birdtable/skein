package superset

import (
	"context"
	"strings"
	"testing"
	"time"
)

const snapshotWithTitles = `{"workspaces":[
 {"id":"w1","terminals":[{"id":"t1","title":"◑ scratch"},{"id":"t2","title":"plain"},{"id":"t3","title":""}]},
 {"id":"w2","terminals":[{"id":"t4","title":"● twin"},{"id":"t5","title":"○ twin"}]}]}`

// #306: a Superset terminal's title is read by the session name it shows
// after Superset's mark; two terminals of one name are left out, and the
// snapshot is asked once per TTL, an unreadable one included.
//
// What it costs when this fails: an OUTSIDE session shows no terminal, or
// the wrong one's, or the view runs superset snapshot on every page.
func TestTerminalTitlesAreReadByTheNameTheyShow(t *testing.T) {
	calls := 0
	reply, fail := snapshotWithTitles, false
	run := func(_ context.Context, argv []string) ([]byte, error) {
		calls++
		if got := strings.Join(argv, " "); got != "superset snapshot --json" {
			t.Errorf("ran %q", got)
		}
		if fail {
			return nil, ErrNotSuperset
		}
		return []byte(reply), nil
	}
	now := time.Unix(1000, 0)
	ts := &Titles{Run: run, TTL: TitlesTTL, Now: func() time.Time { return now }}
	got, err := ts.Get(context.Background())
	if err != nil || len(got) != 2 || got["scratch"] != "◑ scratch" || got["plain"] != "plain" {
		t.Fatalf("titles %v, %v", got, err)
	}
	_, _ = ts.Get(context.Background()) //nolint:errcheck // the cache is the test
	if calls != 1 {
		t.Errorf("%d snapshots inside the TTL", calls)
	}
	now = now.Add(TitlesTTL)
	fail = true
	if got, err := ts.Get(context.Background()); err == nil || got != nil {
		t.Errorf("a snapshot that failed: %v, %v", got, err)
	}
	_, _ = ts.Get(context.Background()) //nolint:errcheck // the cache is the test
	if calls != 2 {
		t.Errorf("%d snapshots: a failed one is asked again inside the TTL", calls)
	}
}
