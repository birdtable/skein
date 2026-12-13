package watch

// A CI run an agent asked to be told of (skein wait): the agent registers a
// wait (spec.WaitRecord) and a round reads each repo that has one once, for
// every wait in it, and tells the waiter once when its run ends. A round
// reads no repo nobody waits on: it sweeps no open pull requests, whose
// every read was a query of the account's shared GitHub budget.

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/tickets"
)

// CIWindow is how long the marks of a CI run told are kept: a round that
// reads no forge, or cannot, never tells one again.
const CIWindow = 2 * time.Hour

// Kinds of a wait's finding. CIWaited is the run ended; its line reads
// "<agent> CI: <repo> run <id> <conclusion> at <sha> · <url>".
const (
	CIWaited     = "CI"
	CIWaitUnseen = "CI wait ended unseen"
)

// isCI is whether kind is one of a CI run's findings, which Round keeps
// marks of for CIWindow and which are told as news, not as a stretch of time.
func isCI(kind string) bool { return kind == CIWaited || kind == CIWaitUnseen }

// ciKept is whether key, a mark in the ledger, is a CI run's told within
// CIWindow of now, which Round keeps whether or not this round found it.
func ciKept(key string, now time.Time) bool {
	parts := strings.SplitN(key, "|", 4)
	if len(parts) < 4 || !isCI(parts[1]) {
		return false
	}
	at, err := time.Parse(time.RFC3339, parts[2])
	return err == nil && now.Sub(at) < CIWindow
}

// WaitReads is one watch's reads of the runs its agents wait on: at most one
// in Every, since a read is a call of a budget every fleet on the machine
// shares and a round can run every few seconds, and what the last could not
// read.
type WaitReads struct {
	Every time.Duration
	last  time.Time
	said  string
}

// Round is the waits' findings when Every has passed since the last read,
// none between reads and none with no forge. It reads the forge only for a
// repo a recorded wait names: with no wait it makes no call. line is what
// to say, "" for nothing: a warning, warn, when a read could not read a
// repo and the read before it said otherwise, and a note when a read reads
// again; each is said once.
func (c *WaitReads) Round(ctx context.Context, forge spec.Forge, project string, record spec.WaitRecord, now time.Time) (found []Finding, line string, warn bool) {
	if forge == nil || !c.last.IsZero() && now.Sub(c.last) < c.Every {
		return nil, "", false
	}
	c.last = now
	var unread []string
	ws, err := record.Waits(ctx, project)
	if err != nil {
		unread = append(unread, "the record of waits: "+err.Error())
	}
	found, wunread := Waits(ctx, forge, ws, now)
	unread = append(unread, wunread...)
	say := strings.Join(unread, "; ")
	switch was := c.said; {
	case say == was:
	case say != "":
		line, warn = "the CI runs agents wait on could not be read, so no run's end is told: "+say, true
	default:
		line = "the CI runs agents wait on read again"
	}
	c.said = say
	return found, line, warn
}

// WiredForge is the forge the waited runs are read through: the ticket
// reader cmd/skein wires, nil where none is wired, as in a test.
func WiredForge() spec.Forge {
	if f, ok := tickets.Reader().(spec.Forge); ok {
		return f
	}
	return nil
}

// Waits is the findings for the waits ws: each wait whose run has ended, once
// and to the agent that asked, and each past its Until with no run seen to
// end, said as unseen. One read of a repo's runs serves all its waits,
// reaching back to the oldest wait's own run, so a run that ended before its
// wait was asked is still told. unread names each repo whose runs could not
// be read, and why: its waits are told nothing and stay until their Until
// (R9: it fails open).
func Waits(ctx context.Context, forge spec.Forge, ws []spec.Wait, now time.Time) (found []Finding, unread []string) {
	var repos []string
	for _, w := range ws {
		if !slices.Contains(repos, w.Repo) {
			repos = append(repos, w.Repo)
		}
	}
	for _, repo := range repos {
		var mine []spec.Wait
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
func endedRun(w spec.Wait, runs []spec.CIRun) (spec.CIRun, bool) {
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
func waitFinding(w spec.Wait, r spec.CIRun) Finding {
	url := ""
	if r.URL != "" {
		url = " · " + r.URL
	}
	return Finding{Wait: &w, Agent: w.Agent, Kind: CIWaited, Since: laterOf(r.Ended, w.Since), Senders: []string{w.Agent}, Run: w.Repo + "/" + r.ID,
		Detail: fmt.Sprintf("%s run %s %s at %s%s", w.Repo, r.ID, r.Conclusion, short(r.SHA), url)}
}

// unseenFinding is w given up at its Until with no run seen to end.
func unseenFinding(w spec.Wait) Finding {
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

// short is a commit's first 9 characters, as git's short form shows it.
func short(sha string) string {
	if len(sha) > 9 {
		return sha[:9]
	}
	return sha
}
