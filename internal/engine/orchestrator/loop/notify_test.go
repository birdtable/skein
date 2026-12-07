package loop

import (
	"context"
	"errors"
	"testing"
	"time"

	notices "github.com/birdtable/skein/internal/adapters/notice/fake"
	pushes "github.com/birdtable/skein/internal/adapters/notify/fake"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
	"github.com/birdtable/skein/internal/watch"
)

// A round's findings are told by the roster's routes, once across rounds:
// a wait on a person is an ask, to the lead's inbox and then, past
// escalate, to the operator's push; a stall is info, pushed once. With the
// notices unread, as with no engine, nothing is told and the error says
// so.
//
// What it costs when this fails: the engine's round tells a lead the same
// wait every round, or tells the operator of a wait nobody routed to them,
// or tells with no memory of telling.
func TestARoundTellsEachFindingOnceByTheRoutes(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	at := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	n := &formation.Notify{Routes: []formation.NotifyRoute{
		{Kinds: []string{formation.NoticeAsk}, To: formation.ToLead, Channels: []string{formation.ChannelInbox}, Escalate: "20m"},
		{Kinds: []string{formation.NoticeAsk, formation.NoticeInfo}, To: formation.ToOperator, Channels: []string{formation.ChannelPush}},
	}}
	findings := []watch.Finding{
		{Agent: "builder-2", Kind: watch.Waiting, Since: at.Add(-time.Hour), Detail: "asks about the schema", Lead: "shop-lead"},
		{Agent: "web-builder", Kind: watch.Stalled, Since: at.Add(-time.Hour), Lead: "shop-lead"},
	}
	store, push := notices.New(), &pushes.Fake{}
	for _, now := range []time.Time{at, at.Add(time.Minute), at.Add(20 * time.Minute), at.Add(21 * time.Minute)} {
		if _, err := (Notify{Dirs: d, Project: "acme", Notify: n, Notices: store, Push: push}).Run(t.Context(), findings, now); err != nil {
			t.Fatal(err)
		}
	}
	held, _, err := inbox.Held(d, "acme", "shop-lead")
	if err != nil || len(held) != 1 || held[0].From != "builder-2" {
		t.Errorf("the lead's inbox holds %+v (%v), want builder-2's wait once", held, err)
	}
	if len(push.Sent) != 2 || push.Sent[0].Title != "acme: web-builder" || push.Sent[1].Title != "acme: builder-2" || push.Sent[1].Priority != 4 {
		t.Errorf("pushed %+v, want the stall at once and the wait past escalate, each once", push.Sent)
	}

	down := &pushes.Fake{}
	if _, err := (Notify{Dirs: d, Project: "acme", Notify: n, Notices: noEngine{}, Push: down}).Run(t.Context(), findings, at); !errors.Is(err, spec.ErrEngineDown) || len(down.Sent) != 0 {
		t.Errorf("with no engine: %v, pushed %+v; want ErrEngineDown and nothing told", err, down.Sent)
	}
}

// noEngine is the notices with no skein-engine to keep them.
type noEngine struct{ spec.Notices }

func (noEngine) OpenNotices(context.Context, string) ([]spec.Notice, error) {
	return nil, spec.ErrEngineDown
}
