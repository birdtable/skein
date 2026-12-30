package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/engine"
	domainroster "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A round whose launcher can't list what it holds plans nothing: it writes
// no watch line, says why once, and keeps its failure among the rounds the
// worker tells the Engine, where status reads it. The next round that reads
// writes its line, and says the rounds run again.
//
// What it costs when this fails: a fleet whose launcher sign-in has expired
// writes a watch line and the same error every round, 180 of them in 30
// minutes on 15 Dec, and status says nothing of it.
func TestAFailedRoundWritesNoWatchLineAndSaysWhyOnce(t *testing.T) { //nolint:paralleltest // serial: capture takes the process's stdout
	swap(t, &watchGap, 100*time.Millisecond)
	p := newProject(t, fmt.Sprintf(twoTops, 10))
	p.worktree(t, "hub")
	p.worktree(t, "solo")
	roster, err := os.ReadFile(p.file)
	if err != nil {
		t.Fatal(err)
	}
	dryRun(t, false)
	fl, code := openFleet(envDirs(t), p.file)
	if fl == nil {
		t.Fatal(code)
	}
	p.fake.Fail["listall"] = errors.New("signed out")
	cost := &engine.Rounds{Now: time.Now}
	// waitFor rewrites the roster, unchanged, a round each time, until
	// cost keeps n rounds
	waitFor := func(n int) bool {
		tick := time.NewTicker(200 * time.Millisecond)
		defer tick.Stop()
		for end := time.After(20 * time.Second); len(cost.Last()) < n; {
			select {
			case <-end:
				return false
			case <-tick.C:
				if len(cost.Last()) > 0 {
					_ = os.WriteFile(p.file, roster, 0o600)
					_ = os.Chtimes(p.file, time.Now(), time.Now())
				}
			}
		}
		return true
	}
	var first []string
	out, _ := capture(t, func() int {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		done := make(chan int)
		go func() { done <- watchMeasured(ctx, fl, cost) }()
		if !waitFor(1) {
			t.Error("no first round")
		}
		first = lines(t)
		if !waitFor(2) {
			t.Error("no second round")
		}
		cancel()
		return <-done
	})
	rounds := cost.Last()
	if len(rounds) < 2 {
		t.Fatalf("rounds kept: %+v", rounds)
	}
	if !strings.Contains(rounds[0].Failed, "could not list what it holds: signed out") || rounds[1].Failed != "" {
		t.Errorf("the rounds' failures: %q, then %q", rounds[0].Failed, rounds[1].Failed)
	}
	if slices.ContainsFunc(first, func(l string) bool { return strings.HasPrefix(l, "watch ") }) {
		t.Errorf("the failed round wrote a watch line: %v", first)
	}
	if !slices.ContainsFunc(lines(t), func(l string) bool { return strings.HasPrefix(l, "watch ") }) {
		t.Errorf("the round that read wrote no watch line: %v", lines(t))
	}
	if n := strings.Count(out, "the fleet's rounds fail"); n != 1 {
		t.Errorf("the failure said %d times, want once:\n%s", n, out)
	}
	says(t, "the watch past a failed round", out, "could not list what it holds: signed out", "the fleet's rounds run again")
}

// Rounds that fail one after another are told to the roster's top agents
// from the third, once a spell, whatever each one's reason, and every other
// open notice stays open: the failed round read nothing else, so it closes
// nothing. A round that runs ends the spell, and the next spell is told
// again.
//
// What it costs when this fails: the top agents get a note every round of
// a long failure, or none; or a failed round closes the notices of every
// stall and wait, and the next round that reads tells them all again.
func TestFailingRoundsAreToldToTheTopAgentsOnceASpell(t *testing.T) { //nolint:paralleltest // serial: capture takes the process's stdout
	p := newProject(t, fmt.Sprintf(twoTops, 10))
	dryRun(t, false)
	fl, code := openFleet(envDirs(t), p.file)
	if fl == nil {
		t.Fatal(code)
	}
	at := time.Date(2026, 12, 15, 14, 0, 0, 0, time.UTC)
	fl.Now = func() time.Time { return at }
	ctx := context.Background()
	notices := engineNotices(envDirs(t).State)
	other := spec.Notice{Project: "acme", Ask: "solo|stalled|2026-12-15T13:00:00Z", Step: 1, Channel: domainroster.ChannelInbox,
		Kind: domainroster.NoticeInfo, To: "hub", Agent: "solo", Text: "solo stalled", State: spec.NoticeSent, Created: at}
	if err := notices.AddNotice(ctx, other); err != nil {
		t.Fatal(err)
	}
	asks := func() map[string][]string {
		t.Helper()
		rows, err := notices.OpenNotices(ctx, "acme")
		if err != nil {
			t.Fatal(err)
		}
		out := map[string][]string{}
		for _, n := range rows {
			out[n.Ask] = append(out[n.Ask], n.To)
		}
		return out
	}
	var k failedRounds
	capture(t, func() int {
		for i, why := range []string{"signed out", "signed out", "no server", "no server", "no server"} {
			k.round(ctx, fl, errors.New("nothing can be planned: "+why))
			at = at.Add(10 * time.Second)
			if got := len(asks()); i < roundsFailingTold-1 && got != 1 {
				t.Errorf("round %d of a spell told: %v", i+1, asks())
			}
		}
		return 0
	})
	got := asks()
	if len(got[other.Ask]) != 1 {
		t.Errorf("the failed rounds closed another finding's notice: %v", got)
	}
	var spells []string
	for ask, to := range got {
		if strings.HasPrefix(ask, "rounds|failing|") {
			spells = append(spells, ask)
			if slices.Sort(to); !slices.Equal(to, []string{"hub", "solo"}) {
				t.Errorf("%s told to %v, want the top agents hub and solo", ask, to)
			}
		}
	}
	if len(spells) != 1 || spells[0] != "rounds|failing|2026-12-15T14:00:00Z" {
		t.Errorf("five failed rounds told %v, want one spell from its first round", spells)
	}
	capture(t, func() int {
		k.round(ctx, fl, nil)
		for range roundsFailingTold {
			k.round(ctx, fl, errors.New("nothing can be planned: signed out"))
			at = at.Add(10 * time.Second)
		}
		return 0
	})
	if n := len(asks()); n != 3 {
		t.Errorf("a second spell after a round that ran: %v, want its own notice", asks())
	}
}
