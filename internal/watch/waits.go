package watch

// A CI run an agent asked to be told of, that is no pull request's head: a
// tag's, a release's, a branch pushed with no pull request. The agent
// registers a wait (facts/waits) and the watch reads each repo that has one
// once, for every wait in it, and tells the waiter once when its run ends
// (#3591). The pull request runs of ci.go stay as they are.

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/facts/waits"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Kinds of a wait's finding. CIWaited is the run ended; its line reads
// "<agent> CI: <repo> run <id> <conclusion> at <sha> · <url>".
const (
	CIWaited     = "CI"
	CIWaitUnseen = "CI wait ended unseen"
)

// isCI is whether kind is one of a CI run's findings, which Round keeps
// marks of for CIWindow and which are told as news, not as a stretch of time.
func isCI(kind string) bool { return kind == CIEnded || kind == CIWaited || kind == CIWaitUnseen }

// Waits is the findings for the waits ws: each wait whose run has ended, once
// and to the agent that asked, and each past its Until with no run seen to
// end, said as unseen. One read of a repo's runs serves all its waits,
// reaching back to the oldest wait's own run, so a run that ended before its
// wait was asked is still told. unread names each repo whose runs could not
// be read, and why: its waits are told nothing and stay until their Until
// (R9: it fails open).
func Waits(ctx context.Context, forge spec.Forge, ws []waits.Wait, now time.Time) (found []Finding, unread []string) {
	var repos []string
	for _, w := range ws {
		if !slices.Contains(repos, w.Repo) {
			repos = append(repos, w.Repo)
		}
	}
	for _, repo := range repos {
		var mine []waits.Wait
		from := now
		for _, w := range ws {
			if w.Repo == repo {
				mine = append(mine, w)
				from = minTime(from, w.From())
			}
		}
		runs, err := forge.Runs(ctx, repo, from)
		if err != nil {
			unread = append(unread, repo+": "+err.Error())
			runs = nil
		}
		for _, w := range mine {
			if r, ok := endedRun(w, runs); ok {
				found = append(found, waitFinding(w, r))
			} else if !now.Before(w.Until) {
				found = append(found, unseenFinding(w))
			}
		}
	}
	return found, unread
}

func minTime(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}

// endedRun is the run among runs that w waits on, once it has ended: its run
// by id, else the first run made on its ref since the wait was asked.
func endedRun(w waits.Wait, runs []spec.CIRun) (spec.CIRun, bool) {
	var got spec.CIRun
	for _, r := range runs {
		hit := w.Run != "" && r.ID == w.Run || w.Run == "" && r.Branch == w.Ref && !r.Created.Before(w.Since)
		if hit && r.Done() && !r.Ended.IsZero() && (got.ID == "" || r.Created.Before(got.Created)) {
			got = r
		}
	}
	return got, got.ID != ""
}

// waitFinding is run r's finding for w, which Round removes w for once it is told. Since is when the wait was told, near
// enough: the later of the run's end and the ask, so a run that ended long
// before it was asked for is told once and its mark is kept as a new one's.
func waitFinding(w waits.Wait, r spec.CIRun) Finding {
	url := ""
	if r.URL != "" {
		url = " · " + r.URL
	}
	return Finding{Wait: &w, Agent: w.Agent, Kind: CIWaited, Since: laterOf(r.Ended, w.Since), Senders: []string{w.Agent}, Run: w.Repo + "/" + r.ID,
		Detail: fmt.Sprintf("%s run %s %s at %s%s", w.Repo, r.ID, r.Conclusion, short(r.SHA), url)}
}

// unseenFinding is w given up at its Until with no run seen to end.
func unseenFinding(w waits.Wait) Finding {
	what := "run " + w.Run
	if w.Run == "" {
		what = "the runs on " + w.Ref
	}
	return Finding{Wait: &w, Agent: w.Agent, Kind: CIWaitUnseen, Since: w.Until, Senders: []string{w.Agent}, Run: w.Repo + "/" + w.Run + w.Ref,
		Detail: fmt.Sprintf("%s %s not seen to end by %s, so skein stopped waiting: read the forge yourself", w.Repo, what, w.Until.UTC().Format("15:04Z"))}
}

func laterOf(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}
