package watch

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	notices "github.com/birdtable/skein/internal/adapters/notice/fake"
	nfake "github.com/birdtable/skein/internal/adapters/notify/fake"
	formation "github.com/birdtable/skein/internal/domain/roster"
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
	var posted []spec.InboxNote
	d := Deps{Notices: rows(), Dirs: paths.Dirs{State: state}, Now: func() time.Time { return now }, Notifier: push,
		Post: func(_ context.Context, _ paths.Dirs, _, _ string, n spec.InboxNote) error {
			posted = append(posted, n)
			return nil
		}}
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

// With no Notifier configured, a finding the roster routes to a person is
// posted to its lead all the same, once, and nothing is sent: the person's
// notice is kept as failed, saying no push channel is named, so a channel
// named later sends it.
//
// What it costs when this fails: a machine with no push channel has a round
// that panics or tells no one, or a person is counted as told who was not.
func TestARoundWithNoNotifierTellsTheLeadAndSendsNothing(t *testing.T) {
	t.Parallel()
	now := t0.Add(20 * time.Minute)
	b := &inbox{}
	d := Deps{Notices: rows(), Notify: pushAsks(), Dirs: paths.Dirs{State: isolate.TempDir(t)}, Now: func() time.Time { return now }, Post: b.post}
	f := []Finding{{Agent: "builder-2", Kind: Stalled, Since: t0, Lead: "shop-lead", Operator: true, Detail: "x"}}
	for range 2 {
		sent, err := Round(t.Context(), "acme", f, d)
		if err != nil && !strings.Contains(err.Error(), spec.NoticeNoChannel) {
			t.Fatal(err)
		}
		for _, s := range sent {
			if s.To != "shop-lead" && s.Err == "" {
				t.Errorf("%s is said to be told, with nothing to send through", s.To)
			}
		}
	}
	if len(b.notes) != 1 {
		t.Errorf("the lead was told %d times, want once", len(b.notes))
	}
	open, err := d.Notices.OpenNotices(t.Context(), "acme")
	if err != nil {
		t.Fatal(err)
	}
	failed := slices.DeleteFunc(open, func(n spec.Notice) bool { return n.To != spec.NoticeToOperator })
	if len(failed) != 1 || failed[0].State != spec.NoticeFailed || failed[0].Err != spec.NoticeNoChannel {
		t.Errorf("the operator's notice is %+v, want one failed for want of a channel", failed)
	}
	push := &nfake.Fake{}
	d.Notifier, now = push, now.Add(24*time.Hour)
	if _, err := Round(t.Context(), "acme", f, d); err != nil || len(push.Sent) != 1 || len(b.notes) != 1 {
		t.Errorf("a channel named later: %v, %d pushed, the lead told %d times; want one push and no second note", err, len(push.Sent), len(b.notes))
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
	_ = filepath.WalkDir(dir, func(p string, e fs.DirEntry, err error) error {
		if err == nil && !e.IsDir() {
			out = append(out, p)
		}
		return nil
	})
	return out
}
