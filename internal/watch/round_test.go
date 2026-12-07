package watch

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"testing"
	"time"

	notices "github.com/birdtable/skein/internal/adapters/notice/fake"
	nfake "github.com/birdtable/skein/internal/adapters/notify/fake"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// rows are a fleet's notices, kept in memory as skein-engine keeps them.
func rows() spec.Notices { return notices.New() }

// pushAsks is a roster's [notify] that pushes the operator every ask: a
// finding past its threshold.
func pushAsks() *formation.Notify {
	return &formation.Notify{Routes: []formation.NotifyRoute{{Kinds: []string{formation.NoticeAsk}, To: formation.ToOperator, Channels: []string{formation.ChannelPush}}}}
}

// A finding past its threshold is posted to its lead whatever the roster
// says, and reaches the operator, a person, only by a [notify] route: with
// none, nothing is pushed. With the notices unread, as with no engine,
// nothing is told and the error says so; the next round with them tells
// it, and nothing is written to the state folder.
//
// What it costs when this fails: the operator is woken by a roster that
// routed nothing to them, or a lead is told a wait every round, or a round
// with no engine tells with no memory of telling and tells again later.
func TestAFindingReachesAPersonOnlyByARoute(t *testing.T) {
	t.Parallel()
	state := isolate.TempDir(t)
	now := t0.Add(20 * time.Minute)
	push := &nfake.Fake{}
	var posted []inbox.Note
	d := Deps{Notices: rows(), Dirs: paths.Dirs{State: state}, Now: func() time.Time { return now }, Notifier: push,
		Post: func(_ paths.Dirs, _, _ string, n inbox.Note) error { posted = append(posted, n); return nil }}
	f := []Finding{{Agent: "builder-2", Kind: Stalled, Since: t0, Lead: "shop-lead", Operator: true, Detail: "x"}}
	for range 2 {
		if _, err := Round(context.Background(), "acme", f, d); err != nil {
			t.Fatal(err)
		}
	}
	if len(posted) != 1 || len(push.Sent) != 0 {
		t.Errorf("with no route: %d posted, %d pushed; want the lead's one post and no push", len(posted), len(push.Sent))
	}

	down := d
	down.Notices, down.Notify, posted = noEngine{}, pushAsks(), nil
	sent, err := Round(context.Background(), "acme", f, down)
	if !errors.Is(err, spec.ErrEngineDown) || len(sent) != 0 || len(posted) != 0 || len(push.Sent) != 0 {
		t.Errorf("with no engine: %v, sent %+v, posted %d, pushed %d; want ErrEngineDown and nothing told", err, sent, len(posted), len(push.Sent))
	}
	down.Notices = rows()
	if _, err := Round(context.Background(), "acme", f, down); err != nil || len(posted) != 1 || len(push.Sent) != 1 {
		t.Errorf("the engine back: %v, posted %d, pushed %d; want the lead and the operator told", err, len(posted), len(push.Sent))
	}
	if left := files(state); len(left) != 0 {
		t.Errorf("the round wrote %v into the state folder; the notices are the engine's", left)
	}
}

// noEngine is the notices with no skein-engine to keep them.
type noEngine struct{ spec.Notices }

func (noEngine) OpenNotices(context.Context, string) ([]spec.Notice, error) {
	return nil, spec.ErrEngineDown
}

// files are the files under dir.
func files(dir string) []string {
	var out []string
	_ = filepath.WalkDir(dir, func(p string, e fs.DirEntry, err error) error { //nolint:errcheck // an unread folder holds nothing the round wrote
		if err == nil && !e.IsDir() {
			out = append(out, p)
		}
		return nil
	})
	return out
}
