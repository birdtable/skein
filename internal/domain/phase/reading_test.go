package phase

import (
	"strings"
	"testing"
	"time"
)

// tables are a project's phases as its roster writes them.
func tables(name string) (Rules, bool) {
	r, ok := map[string]Rules{
		"building": {Roles: []string{Any}, Repos: []string{Any}},
		"paused":   {Repos: []string{"acme/hq"}, Unattended: true, Ask: []string{"hub"}},
	}[name]
	return r, ok
}

// A kept phase serves until it is max_age old and not a moment after, and
// never when it was read later than now, as a clock set back makes it.
//
// What it costs when this fails: a push is judged by a phase the project
// left, for as long as the clock is behind, or for one read past its age.
func TestAKeptPhaseIsYoungOnlyUnderItsAge(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 10, 21, 8, 0, 0, 0, time.UTC)
	const age = 10 * time.Minute
	for since, want := range map[time.Duration]bool{0: true, age - 1: true, age: false, age + 1: false, -1: false} {
		if got := Young(at, at.Add(since), age); got != want {
			t.Errorf("read %s ago, max_age %s: young %v, want %v", since, age, got, want)
		}
	}
}

// What a reading allows and says, for a phase its roster lists, one it does
// not, a file that is none, and a project with no phase.
//
// What it costs when this fails: a typo in the phase file opens the gate, or
// a paused project's builder asks a person who is asleep.
func TestAReadingAllowsWhatItsTableSays(t *testing.T) {
	t.Parallel()
	const where = "phase.json in acme/hq"
	at := time.Date(2026, 10, 21, 8, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		name, body, line, allows string
		hq, shop, hub, builder   bool // a push to acme/hq, to acme/shop; a question of hub's, of a builder's
	}{
		{name: "paused", body: `{"phase":"paused","since":"2026-10-21","decision":"ruling-12","rule":"no starts"}`,
			line:   "paused, since 2026-10-21 (ruling-12): no starts",
			allows: "starts nothing; pushes to acme/hq; unattended: questions go to your lead, not a person", hq: true, hub: true},
		{name: "building", body: `{"phase":" building ","decision":"ruling-13"}`, line: "building (ruling-13)",
			allows: "starts any; pushes to any", hq: true, shop: true, hub: true, builder: true},
		{name: "no table", body: `{"phase":"frozen","decision":"ruling-9"}`,
			line: `unread: the phase is "frozen", and skein.toml has no [states.frozen] saying what it allows`, hub: true, builder: true},
		{name: "no decision", body: `{"phase":"paused"}`, line: "unread: " + where + ": the phase file has no decision", hub: true, builder: true},
	} {
		r := Judge(where, []byte(c.body), at, tables)
		if r.Line() != c.line || r.Allows() != c.allows {
			t.Errorf("%s: %q, %q; want %q, %q", c.name, r.Line(), r.Allows(), c.line, c.allows)
		}
		if hq, shop := r.RepoAllowed("acme/hq"), r.RepoAllowed("acme/shop"); hq != c.hq || shop != c.shop {
			t.Errorf("%s: a push to hq %v, to shop %v; want %v, %v", c.name, hq, shop, c.hq, c.shop)
		}
		if hub, builder := r.MayAsk("hub", "lead"), r.MayAsk("builder-2", "builder"); hub != c.hub || builder != c.builder {
			t.Errorf("%s: the hub may ask %v, a builder %v; want %v, %v", c.name, hub, builder, c.hub, c.builder)
		}
	}
	var none Reading
	if none.Line() != "" || none.Allows() != "" || !none.RepoAllowed("acme/shop") || !none.MayAsk("builder-2", "builder") {
		t.Errorf("a project with no phase is not always building: %+v", none)
	}
}

// A phase file past MaxFile is refused before it is read as JSON.
func TestAPhaseFilePastItsSizeIsRefused(t *testing.T) {
	t.Parallel()
	body := `{"phase":"paused","decision":"` + strings.Repeat("x", MaxFile) + `"}`
	if _, err := Parse([]byte(body)); err == nil || !strings.Contains(err.Error(), "more than the") {
		t.Errorf("a file of %d bytes: %v", len(body), err)
	}
}

// Parse never panics, and a phase file it takes has a phase and a decision.
func FuzzParse(f *testing.F) {
	f.Add([]byte(`{"phase":"paused","decision":"ruling-12"}`))
	f.Add([]byte(`{"phase":" ","decision":"x"}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		p, err := Parse(b)
		if err == nil && (p.Phase == "" || p.Decision == "") {
			t.Errorf("%+v", p)
		}
	})
}
