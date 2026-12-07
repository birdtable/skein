package waitfor

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/contract"
)

type runForge struct {
	spec.Forge
	run spec.CIRun
	err error
}

func (f runForge) Run(context.Context, string, string) (spec.CIRun, error) { return f.run, f.err }

// A wait on a run keeps the time the forge made the run, which may be long
// before the ask, so the watch's read reaches back to it; a wait on a tag
// reaches back a short grace; a dry run writes nothing; a run the forge
// cannot read, a bad ask and the operator record nothing.
//
// What it costs when this fails: a run that ended before the ask is never
// told, or a wait is recorded that the watch can never answer.
func TestAWaitOnARunKeepsWhenTheRunWasMade(t *testing.T) {
	t.Parallel()
	kept := &contract.Kept{}
	f := &formation.Formation{Project: "acme", Agents: []formation.Agent{{Name: "builder"}}}
	now := time.Date(2026, 12, 6, 3, 0, 0, 0, time.UTC)
	made := now.Add(-3 * time.Hour)
	forge := runForge{run: spec.CIRun{ID: "77", Created: made}}
	ask := func(a Ask, forge spec.Forge, dry bool) error {
		a.Now = now
		_, err := Record(context.Background(), forge, kept, f, a, dry)
		return err
	}
	byRun := Ask{Agent: "builder", Repo: "acme/shop", On: "77", For: 4 * time.Hour}

	if err := ask(byRun, forge, true); err != nil {
		t.Fatal(err)
	}
	if got, err := kept.Waits(context.Background(), "acme"); err != nil || got != nil {
		t.Fatalf("a dry run recorded %+v %v", got, err)
	}
	if err := ask(byRun, forge, false); err != nil {
		t.Fatal(err)
	}
	if err := ask(Ask{Agent: "builder", Repo: "acme/shop", On: "v0.3.0", For: time.Hour}, nil, false); err != nil {
		t.Fatal(err)
	}
	got, err := kept.Waits(context.Background(), "acme")
	if err != nil || len(got) != 2 {
		t.Fatalf("%+v %v", got, err)
	}
	if got[0].Ref != "v0.3.0" || !got[0].Since.Equal(now.Add(-refGrace)) || got[1].Run != "77" || !got[1].Created.Equal(made) || !got[1].Until.Equal(now.Add(4*time.Hour)) {
		t.Errorf("recorded %+v", got)
	}

	for name, c := range map[string]struct {
		a     Ask
		forge spec.Forge
		usage bool
	}{
		"the operator": {Ask{Agent: formation.Operator, Repo: "acme/shop", On: "1", For: time.Hour}, forge, true},
		"no agent":     {Ask{Agent: "ghost", Repo: "acme/shop", On: "1", For: time.Hour}, forge, true},
		"a bad repo":   {Ask{Agent: "builder", Repo: "shop", On: "1", For: time.Hour}, forge, true},
		"no time":      {Ask{Agent: "builder", Repo: "acme/shop", On: "1"}, forge, true},
		"unread run":   {Ask{Agent: "builder", Repo: "acme/shop", On: "78", For: time.Hour}, runForge{err: errors.New("gh: 404")}, false},
		"no forge":     {Ask{Agent: "builder", Repo: "acme/shop", On: "79", For: time.Hour}, nil, false},
	} {
		err := ask(c.a, c.forge, false)
		if err == nil || errors.Is(err, ErrUsage) != c.usage {
			t.Errorf("%s: %v, want a refusal (usage %v)", name, err, c.usage)
		}
	}
	if got, _ := kept.Waits(context.Background(), "acme"); len(got) != 2 {
		t.Errorf("a refused ask recorded: %+v", got)
	}
}
