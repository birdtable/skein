package loop

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/domain/notice"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/watch"
)

// Notify is a round's notice step for one fleet: its roster's [notify],
// the fleet's notices, which skein-engine keeps, and the operator's push
// channel (nil for none); an agent's channel is its inbox.
type Notify struct {
	Dirs    paths.Dirs
	Project string
	Notify  *formation.Notify
	Notices spec.Notices
	Push    spec.Notifier
}

// Run tells each finding by the routes once, as the notices remember: each
// finding is an ask of the notice decision. Where the notices can't be
// read, as with no engine, nothing is told and the error says why: the
// next round tells what this one could not.
func (s Notify) Run(ctx context.Context, findings []watch.Finding, now time.Time) (notice.Result, error) {
	r := notice.Round{Project: s.Project, Notify: s.Notify, Now: now, Asks: Asks(findings, now), Store: s.Notices, Send: sender(s.Dirs, s.Project, s.Push, now)}
	return r.Run(ctx)
}

// Asks are findings as the notice decision takes them: an agent waiting on
// a person is an ask, anything else is info. The key is the finding's
// episode, so the same wait is the same ask round after round.
func Asks(findings []watch.Finding, now time.Time) []notice.Ask {
	out := make([]notice.Ask, 0, len(findings))
	for _, f := range findings {
		kind := formation.NoticeInfo
		if strings.HasPrefix(f.Kind, "waiting on ") {
			kind = formation.NoticeAsk
		}
		out = append(out, notice.Ask{Key: f.Key(), Agent: f.Agent, Lead: f.Lead, Kind: kind, Text: f.Line(now)})
	}
	return out
}

// sender sends a notice's text through its channel: push to the
// operator's, inbox to the agent's.
func sender(d paths.Dirs, project string, push spec.Notifier, now time.Time) notice.Sender {
	return func(ctx context.Context, n spec.Notice, text string) error {
		switch n.Channel {
		case formation.ChannelPush:
			if push == nil {
				return fmt.Errorf("no push channel: machine.toml's [notify] names none")
			}
			priority := 3
			if n.Kind != formation.NoticeInfo {
				priority = 4
			}
			note := spec.Note{Title: project + ": " + n.Agent, Body: text, Priority: priority, Tags: []string{"skein", n.Kind}}
			_, err := push.Send(ctx, spec.Route{}, note, nil)
			return err
		case formation.ChannelInbox:
			return inbox.Post(d, project, n.To, inbox.Note{ID: spool.NewID(now), At: now, From: n.Agent, Text: text}) //nolint:contextcheck // the inbox is a local file: a post takes no context, as the watch's always has
		}
		return fmt.Errorf("no channel %q: skein sends through %s", n.Channel, strings.Join(formation.NotifyChannels(), " and "))
	}
}
