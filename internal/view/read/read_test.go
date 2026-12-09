package read_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/app/bound"
	observed "github.com/birdtable/skein/internal/app/observe/contract"
	api "github.com/birdtable/skein/internal/app/query/shape"
	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/registry"
	"github.com/birdtable/skein/internal/tooling/readtest"
	"github.com/birdtable/skein/internal/view/read"
)

var bg = context.Background()

func agents(t *testing.T, s api.Snapshot) map[string]api.Agent {
	t.Helper()
	out := map[string]api.Agent{}
	for _, a := range s.Agents {
		out[a.Name] = a
	}
	return out
}

// Each fixture agent's state, from its own record and the process table
// first, its transcripts and binding for one that never ran: working,
// waiting on you, unknown with the reason for one whose session ended, and
// not started for an on-demand agent nothing holds.
//
// What it costs when this fails: an agent whose session ended reads as
// idle, or one never started reads as unknown for ever.
func TestEachAgentsStateIsTheRuntimesOwn(t *testing.T) {
	r := read.New(readtest.Config(t))
	s, err := r.Snapshot(bg, "acme", time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	a := agents(t, s)
	for name, want := range map[string]string{"hub": "working", "shop-lead": "waiting on you", "builder-2": "unknown", "builder-3": "not started", "hub/Explore": "working"} {
		if a[name].State != want {
			t.Errorf("%s is %q (%s), want %q", name, a[name].State, a[name].Why, want)
		}
	}
	if !strings.Contains(a["builder-2"].Why, "run ledger") {
		t.Errorf("builder-2's unknown says %q", a["builder-2"].Why)
	}
	if a["builder-3"].Desired != "on demand" {
		t.Error("builder-3 lost on demand")
	}
	if !s.Live || len(s.NeedsYou) != 1 || s.NeedsYou[0].Agent != "shop-lead" {
		t.Errorf("live %v, needs you %+v", s.Live, s.NeedsYou)
	}
}

// Every value comes from where it says: the summary from the roster, the
// account from the switcher, the context from the transcript, the step in
// flight, the tree's footprint, the worktree. What was not read is null:
// shop-lead's footprint, which the system would not give, makes its memory
// and the project's null, never a partial sum.
func TestEveryValueNamesItsSourceAndUnreadIsNull(t *testing.T) {
	r := read.New(readtest.Config(t))
	s, _ := r.Snapshot(bg, "acme", time.Time{})
	a := agents(t, s)
	hub, lead, b2 := a["hub"], a["shop-lead"], a["builder-2"]
	if hub.Responsibility == nil || !strings.HasPrefix(*hub.Responsibility, "Delivery") || lead.Responsibility != nil {
		t.Errorf("responsibility: %v %v", hub.Responsibility, lead.Responsibility)
	}
	if hub.Account == nil || *hub.Account != "work" || b2.Account != nil {
		t.Errorf("account: %v %v", hub.Account, b2.Account)
	}
	if hub.Context == nil || hub.Context.Used == nil || *hub.Context.Used != 161408 || *hub.Context.Compactions != 1 || hub.Context.Limit != 400_000 {
		t.Errorf("context: %+v", hub.Context)
	}
	if hub.Doing == nil || hub.Doing.Tool != "Agent" || hub.Doing.Summary != nil || hub.Doing.Source != api.FromTranscript {
		t.Errorf("doing: %+v", hub.Doing)
	}
	// a call in flight is the working hub's alone; the lead waiting on a
	// prompt has its newest call as last, with its start and no duration
	if hub.Last != nil || lead.Doing != nil || lead.Last == nil || lead.Last.Tool != "Bash" || lead.Last.Since.IsZero() {
		t.Errorf("doing and last: hub %+v, lead %+v %+v", hub.Last, lead.Doing, lead.Last)
	}
	// The heartbeat is the replies and tool calls in each of the last 30
	// minutes, by their own timestamps, and its rate is their sum over 30.
	beats := 0
	for _, v := range hub.Turns {
		beats += v
	}
	if len(hub.Turns) != 30 || beats == 0 || hub.Heartbeat == nil || *hub.Heartbeat != float64(beats)/30 {
		t.Errorf("heartbeat %v over %v", hub.Heartbeat, hub.Turns)
	}
	want := int64(380+55+2+120) << 20
	if hub.Usage == nil || hub.Usage.MemMean == nil || *hub.Usage.MemMean != want || hub.Usage.Samples != 1 || !hub.Usage.Thin {
		t.Errorf("hub's usage: %+v", hub.Usage)
	}
	if lead.Usage == nil || lead.Usage.MemMean != nil || s.Usage == nil || s.Usage.MemMean != nil {
		t.Errorf("a partial footprint was summed: %+v %+v", lead.Usage, s.Usage)
	}
	if hub.Git == nil || *hub.Git.Unpushed != 0 || b2.Git == nil || *b2.Git.Dirty != 3 || b2.Git.Unpushed != nil || lead.Git != nil {
		t.Errorf("git: %+v %+v %+v", hub.Git, b2.Git, lead.Git)
	}
	if hub.Open.RemoteControl != nil {
		t.Error("a Remote Control name for a session skein did not start")
	}
	var saw []string
	for _, u := range s.Unread {
		saw = append(saw, u.What)
	}
	for _, w := range []string{"the hook events", "shop-lead's worktree", "shop-lead's footprint (pid 4250)"} {
		if !strings.Contains(strings.Join(saw, "|"), w) {
			t.Errorf("unread lacks %q: %v", w, saw)
		}
	}
}

// The snapshot's agent carries what the panel draws of it: the worktree git
// was read in, and the tokens since midnight, the same as the agent's own
// detail says. Both were left empty, so the page showed a blank
// worktree and "— written" for an agent whose numbers were served.
//
// What it costs when this fails: the page says none where the truth is some.
func TestTheSnapshotsAgentCarriesItsWorktreeAndTodaysTokens(t *testing.T) {
	r := read.New(readtest.Config(t))
	s, err := r.Snapshot(bg, "acme", time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	d, err := r.Agent(bg, "acme", "hub", read.Window{})
	if err != nil {
		t.Fatal(err)
	}
	hub := agents(t, s)["hub"]
	if hub.Git == nil || hub.Git.Path == "" || filepath.Base(hub.Git.Path) != "hub" || d.Agent.Git == nil || d.Agent.Git.Path != hub.Git.Path {
		t.Errorf("the hub's worktree: snapshot %+v, detail %+v", hub.Git, d.Agent.Git)
	}
	if hub.Today == nil || d.Tokens.Today == nil || *hub.Today != *d.Tokens.Today || hub.Today.Output == 0 {
		t.Errorf("the hub's tokens today: snapshot %+v, detail %+v", hub.Today, d.Tokens.Today)
	}
}

// Messages are rebuilt from both ends: a send and its arrival joined
// on the sender and the text, whitespace aside; a send whose receiver is
// ours, read, and holds no arrival is not delivered; one to the outside is
// unread; an arrival with no send is received. Sideways and outside are
// marked, and another registered project's agent is labelled with it.
//
// What it costs when this fails: a message shows twice, or one that never
// arrived reads as delivered.
func TestMessagesAreJoinedFromBothEnds(t *testing.T) {
	r := read.New(readtest.Config(t))
	d, err := r.Agent(bg, "acme", "hub", read.Window{})
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Messages) != 5 {
		t.Fatalf("%d messages: %+v", len(d.Messages), d.Messages)
	}
	type key struct{ from, to string }
	got := map[key]api.Message{}
	for _, m := range d.Messages {
		got[key{m.From, m.To}] = m
	}
	cases := []struct {
		k          key
		provenance string
		delivered  *bool
		sideways   bool
		outside    bool
	}{
		{key{"hub", "shop-lead"}, "both", ptr(true), false, false},
		{key{"shop-lead", "hub"}, "both", ptr(true), false, false},
		{key{"hub", "builder-2"}, "sent", ptr(false), true, false},
		{key{"hub", "reviewer"}, "sent", nil, false, true},
		{key{"reviewer", "hub"}, "received", ptr(true), false, true},
	}
	for _, c := range cases {
		m, ok := got[c.k]
		if !ok {
			t.Errorf("no message %v", c.k)
			continue
		}
		if m.Provenance != c.provenance || (m.Delivered == nil) != (c.delivered == nil) || (m.Delivered != nil && *m.Delivered != *c.delivered) ||
			m.Sideways != c.sideways || m.Outside != c.outside || m.Text == nil {
			t.Errorf("%v: %+v", c.k, m)
		}
	}
	s, _ := r.Snapshot(bg, "acme", time.Time{})
	if len(s.Outside) != 1 || s.Outside[0].Label != "tidy · reviewer" || s.Outside[0].Project != "tidy" {
		t.Errorf("outside: %+v", s.Outside)
	}
	rel, err := r.Relations(bg, "acme", "hub", read.Window{})
	if err != nil || strings.Join(rel.Messaged, ",") != "builder-2,reviewer,shop-lead" || strings.Join(rel.Spawned, ",") != "hub/Explore" ||
		strings.Join(rel.Chain, ",") != "operator" || strings.Join(rel.Reports, ",") != "shop-lead" {
		t.Errorf("%+v %v", rel, err)
	}
}

func ptr[T any](v T) *T { return &v }

// A past moment's state is its hook events' alone: with none in
// skein-engine's rows every agent is unknown, saying so, with the
// transcripts' part as it stood then.
func TestAPastMomentIsUnknownWithItsTranscripts(t *testing.T) {
	r := read.New(readtest.Config(t))
	s, err := r.Snapshot(bg, "acme", readtest.Now.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	hub := agents(t, s)["hub"]
	if s.Live || hub.State != "unknown" || !strings.Contains(hub.Why, "no hook event of it read from skein-engine") || hub.StateSource != nil || hub.Context == nil || *hub.Context.Used != 61105 ||
		hub.Doing != nil || hub.Usage != nil || hub.Account != nil || hub.Git != nil {
		t.Errorf("%+v", hub)
	}
}

// A record that could not be read could be any agent's: those it might be
// are unknown, never not started.
func TestAnUnreadableRecordLeavesItsAgentsUnknown(t *testing.T) {
	cfg := readtest.Config(t)
	claude := t.TempDir()
	if err := os.MkdirAll(filepath.Join(claude, "sessions"), 0o700); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(claude, "sessions", "4999.json"), []byte("{"), 0o600)
	cfg.ClaudeDir = claude
	s, err := read.New(cfg).Snapshot(bg, "acme", time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range s.Agents {
		if a.State != "unknown" || !strings.Contains(a.Why, "could not be read") {
			t.Errorf("%s: %s (%s)", a.Name, a.State, a.Why)
		}
	}
}

// The process table that cannot be read leaves every live session unknown
// and every tree null, never idle or empty.
func TestAnUnreadProcessTableIsUnknownNeverIdle(t *testing.T) {
	cfg := readtest.Config(t)
	cfg.Procs = func() (proc.Table, error) { return nil, errors.New("ps: not permitted") }
	s, err := read.New(cfg).Snapshot(bg, "acme", time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	hub := agents(t, s)["hub"]
	if hub.State != "unknown" || hub.Usage != nil || s.Usage != nil {
		t.Errorf("%+v", hub)
	}
}

// A binding that will not read is unknown, and a binding's session id
// resolves a message addressed by it to its agent.
func TestABindingNamesItsAgent(t *testing.T) {
	cfg := readtest.Config(t)
	pid := 4101
	if err := bound.Write(cfg.Dirs, state.Binding{Project: "acme", Agent: "builder-3", SessionID: "55555555-5555-4555-8555-555555555555", PID: &pid}); err != nil {
		t.Fatal(err)
	}
	s, _ := read.New(cfg).Snapshot(bg, "acme", time.Time{})
	if b3 := agents(t, s)["builder-3"]; b3.State != "unknown" || b3.Open.RemoteControl == nil || *b3.Open.RemoteControl != "acme · builder-3" {
		t.Errorf("a bound agent with no record: %+v", b3)
	}
	path, _ := cfg.Dirs.Binding("acme", "builder-3")
	_ = os.WriteFile(path, []byte("{"), 0o600)
	s, _ = read.New(cfg).Snapshot(bg, "acme", time.Time{})
	if b3 := agents(t, s)["builder-3"]; b3.State != "unknown" || !strings.Contains(b3.Why, "binding") {
		t.Errorf("a broken binding: %+v", b3)
	}
}

// History reaches as far back as the oldest transcript, and before it a
// bucket has no source: a gap, said, never quiet. Its range names the
// oldest transcript and no spool, whatever day files an old spool left;
// history does not read the hook events by bucket, and says so.
//
// What it costs when this fails: a day before any transcript reads as a
// quiet day, or the page offers a spool range from files skein no longer
// writes.
func TestHistoryIsAGapBeforeTheOldestTranscript(t *testing.T) {
	r := read.New(readtest.Config(t))
	h, err := r.History(bg, "acme", read.Window{From: time.Date(2026, 10, 18, 0, 0, 0, 0, time.UTC)}, "day")
	if err != nil {
		t.Fatal(err)
	}
	if len(h.Buckets) != 4 || len(h.Buckets[0].Sources) != 0 || h.Buckets[0].Tokens != nil || len(h.Buckets[1].Sources) != 1 {
		t.Fatalf("%+v", h.Buckets)
	}
	today := h.Buckets[3]
	if today.Messages != 5 || today.Turns != 5 || today.Tokens.Input != 962 {
		t.Errorf("today: %+v %+v", today, today.Tokens)
	}
	if h.Range.Transcript == nil || !h.Range.Transcript.Equal(time.Date(2026, 10, 19, 9, 0, 0, 0, time.UTC)) || h.Range.Spool != nil {
		t.Errorf("range %+v", h.Range)
	}
	if _, err := r.History(bg, "acme", read.Window{From: readtest.Now.AddDate(0, 0, -30)}, "minute"); !errors.Is(err, read.ErrBadRequest) {
		t.Errorf("43,200 minutes: %v", err)
	}

	cfg := readtest.Config(t)
	cfg.Dirs.State = t.TempDir()
	events := filepath.Join(cfg.Dirs.State, "acme", "events")
	_ = os.MkdirAll(events, 0o700)
	_ = os.WriteFile(filepath.Join(events, "2026-10-20.jsonl"), nil, 0o600)
	cfg.LastHooks = func(string) observed.HookRows {
		return func(context.Context, []string, time.Time, time.Time) ([]spec.LastHook, error) { return nil, nil }
	}
	h, err = read.New(cfg).History(bg, "acme", read.Window{}, "")
	if err != nil {
		t.Fatal(err)
	}
	if h.Range.Spool != nil || h.Bucket != "hour" {
		t.Errorf("a day file of the old spool was read: %+v, bucket %q", h.Range, h.Bucket)
	}
	var why []string
	for _, u := range h.Unread {
		if u.What == "history from the hook events" {
			why = append(why, u.Why)
		}
	}
	if len(why) != 1 || !strings.Contains(why[0], "by bucket") {
		t.Errorf("the hook events wired: history says %q of them; want that it does not read them by bucket", why)
	}
}

// With no index to read the hook events from, a live snapshot
// says so once, "the hook events" unread, does not name the hook among its
// sources, and each live agent's state names the list or the records that
// said it instead; a past snapshot says so once too, its states unknown,
// with nothing else to fall back on.
//
// What it costs when this fails: the page shows a state as the hook events'
// that the list said, or hides that the hook events were not read.
func TestHookEventsNotReadAreSaidAndTheListSaysTheState(t *testing.T) {
	cfg := readtest.Config(t)
	cfg.Dirs.State = t.TempDir()
	cfg.LastHooks = func(string) observed.HookRows {
		return func(context.Context, []string, time.Time, time.Time) ([]spec.LastHook, error) {
			return nil, errors.New("skein-engine did not answer: down")
		}
	}
	s, err := read.New(cfg).Snapshot(bg, "acme", time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	said := 0
	for _, u := range s.Unread {
		if u.What == "the hook events" {
			said++
			if !strings.Contains(u.Why, "skein-engine did not answer") || u.Source != api.FromHook {
				t.Errorf("unread: %+v", u)
			}
		}
	}
	if said != 1 || slices.Contains(s.Sources, api.FromHook) {
		t.Errorf("the hook events unread %d times, sources %v", said, s.Sources)
	}
	for _, a := range s.Agents {
		if a.StateSource != nil && *a.StateSource == api.FromHook {
			t.Errorf("%s's state from the hook events that were not read", a.Name)
		}
	}
	if hub := agents(t, s)["hub"]; hub.StateSource == nil {
		t.Errorf("hub's state names no source: %+v", hub)
	}
	past, err := read.New(cfg).Snapshot(bg, "acme", readtest.Now.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	said = 0
	for _, u := range past.Unread {
		if u.What == "the hook events" {
			said++
			if !strings.Contains(u.Why, "each state at that moment is unknown") || strings.Contains(u.Why, "the list") {
				t.Errorf("a past snapshot's unread hook events: %+v", u)
			}
		}
	}
	if said != 1 {
		t.Errorf("a past snapshot says its hook events unread %d times", said)
	}
}

// Home merges every project's and the machine's: needs-you across
// projects, an account over the switch threshold in the accounts alone, a
// missing project kept.
func TestHomeIsEveryProjectAndTheMachine(t *testing.T) {
	h, err := read.New(readtest.Config(t)).Home(bg)
	if err != nil {
		t.Fatal(err)
	}
	if len(h.Projects) != 3 || h.Projects[2].Status != registry.Missing || h.Projects[0].Running != 2 || h.Projects[0].Total != 4 {
		t.Errorf("%+v", h.Projects)
	}
	if h.Machine.Running != 2 || h.Machine.Cap == nil || *h.Machine.Cap != 12 || h.Machine.UsedBytes != nil || h.Machine.Pressure != "normal" {
		t.Errorf("%+v", h.Machine)
	}
	if h.SwitchPct == nil || *h.SwitchPct != 85 || len(h.Accounts) != 3 {
		t.Errorf("accounts %+v %v", h.Accounts, h.SwitchPct)
	}
	kinds := ""
	for _, n := range h.NeedsYou {
		kinds += n.Kind + ","
	}
	// claude:work is over the switch line, and no one can lift a limit:
	// it is told in the accounts, never as a need (state.NeedOf)
	if kinds != "question," {
		t.Errorf("needs you %s: %+v", kinds, h.NeedsYou)
	}
}

// machine.toml's path is served from ~, so the page never shows the home
// folder's name, whose name is often its person's.
func TestTheMachineFileIsServedFromHome(t *testing.T) {
	cfg := readtest.Config(t)
	cfg.Dirs.Home = filepath.Dir(cfg.MachineFile)
	h, err := read.New(cfg).Home(bg)
	if err != nil {
		t.Fatal(err)
	}
	if h.Machine.ConfigFile != "~/machine.toml" || h.Machine.Config != api.ConfigRead {
		t.Errorf("machine.toml served as %q, %q", h.Machine.ConfigFile, h.Machine.Config)
	}
}

// The capacity plan says unread, never a number, for what it could not
// read: a registry that refuses to read (a config file another account can
// write) leaves it without roles, saying so; a role with no live agent to
// sample leaves the cap null and the binding limit unread; an unknown
// profile is ErrNoProfile; and "here" is the machine's own RAM and cores.
// Which limit binds once every role is sampled is fit's, held by
// TestThePlanSaysWhichLimitBinds.
//
// What it costs when this fails: the plan panics on a refused registry, or
// shows a cap computed without a sample of every role it counts.
func TestTheCapacityPlanSaysWhatItCouldNotRead(t *testing.T) { //nolint:paralleltest // serial: readtest.Config sets the state folder with t.Setenv
	cfg := readtest.Config(t)
	refused := errors.New("skein.toml is not read: owned by uid 65534")
	cfg.Projects = func() ([]registry.Project, error) { return nil, refused }
	c, err := read.New(cfg).Capacity(bg, "mini")
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Roles) != 0 || !slices.ContainsFunc(c.Unread, func(u api.Unread) bool {
		return u.What == "the roles" && strings.Contains(u.Why, refused.Error())
	}) {
		t.Errorf("a refused registry planned as: roles %v, unread %v", c.Roles, c.Unread)
	}

	cfg = readtest.Config(t)
	cfg.Footprint = func(int) (int64, error) { return 100 << 20, nil }
	cfg.Projects = func() ([]registry.Project, error) {
		ps, err := readtest.Projects()
		if err != nil {
			return nil, err
		}
		return ps[:1], nil
	}
	c, err = read.New(cfg).Capacity(bg, "mini")
	if err != nil {
		t.Fatal(err)
	}
	// builder has no live agent to sample.
	if c.Cap != nil || c.Binds != "unread" {
		t.Errorf("a role with no sample planned: %+v", c)
	}
	if _, err := read.New(cfg).Capacity(bg, "studio"); !errors.Is(err, read.ErrNoProfile) {
		t.Errorf("an unknown profile: %v", err)
	}
	here, err := read.New(cfg).Capacity(bg, "here")
	if err != nil || here.Profile.RAM != 64<<30 || here.Profile.Cores != 10 {
		t.Errorf("auto: %+v %v", here.Profile, err)
	}
}

// One snapshot of 30 sessions with 30 days of transcripts each does the
// work of a cold snapshot and no more: it parses each agent's newest
// transcript, 30 of the 900 and every byte of each, and a warm snapshot
// after it parses nothing. The work is counted, not timed, and read once: a
// reader that parses more files, or a file again, fails it on any machine
// at any load (no retry, no best of N). The half
// second the view's first answer is held to is a time budget, measured at
// low load, not here (#3089).
//
// What it costs when this fails: the view's first answer reads a month of
// every agent's transcripts, 27 MB here and gigabytes on a live fleet.
func TestThirtySessionsAnswerInHalfASecond(t *testing.T) {
	if testing.Short() {
		t.Skip("writes 900 transcripts")
	}
	cfg := benchConfig(t, 30, 30)
	newest := newestTranscripts(t, cfg.ClaudeDir)
	if len(newest.sizes) != 30 {
		t.Fatalf("the bench wrote %d agents' transcripts, want 30", len(newest.sizes))
	}
	r := read.New(cfg)
	if _, err := r.Snapshot(bg, "acme", time.Time{}); err != nil {
		t.Fatal(err)
	}
	cold := r.Parsed()
	s, err := r.Snapshot(bg, "acme", time.Time{})
	if err != nil || len(s.Agents) != 30 {
		t.Fatalf("%d agents, %v", len(s.Agents), err)
	}
	if err := heldTo(cold, r.Parsed()-cold, newest.total); err != nil {
		t.Fatal(err)
	}
}

// heldTo is the reader's counted bound: a cold snapshot parses want bytes,
// the newest transcript of each agent, and a warm one parses none.
func heldTo(cold, warm, want int64) error {
	if cold != want || warm != 0 {
		return fmt.Errorf("a cold snapshot parsed %d bytes and a warm one %d more; want %d, each agent's newest transcript, and 0", cold, warm, want)
	}
	return nil
}

// parsedOf is the bytes reads fresh readers parse over cfg, each a cold
// snapshot and then a warm one, together: reads above one is the
// selftest's stand-in for a reader that does that many times the work.
func parsedOf(t *testing.T, cfg read.Config, reads int) (cold, warm int64) {
	t.Helper()
	for range reads {
		r := read.New(cfg)
		if _, err := r.Snapshot(bg, "acme", time.Time{}); err != nil {
			t.Fatal(err)
		}
		c := r.Parsed()
		if _, err := r.Snapshot(bg, "acme", time.Time{}); err != nil {
			t.Fatal(err)
		}
		cold, warm = cold+c, warm+r.Parsed()-c
	}
	return cold, warm
}

// The counted bound's selftest: one reader is held to it, and a
// reader that does three times its work, three cold reads in the place of
// one, fails it, on any machine at any load. It replaces a selftest of the
// 50 ms CPU budget that ran only when one read spent over a third of it,
// and failed when one read took 17.07 ms and three came to 48.9 ms.
//
// What it costs when this fails: the bound passes a reader that parses
// more than it needs, or fails one that does not.
func TestTheCPUBudgetCatchesAReaderThreeTimesSlower(t *testing.T) {
	cfg := benchConfig(t, 30, 3)
	want := newestTranscripts(t, cfg.ClaudeDir).total
	if cold, warm := parsedOf(t, cfg, 1); heldTo(cold, warm, want) != nil {
		t.Fatalf("one reader failed the bound it is held to: %v", heldTo(cold, warm, want))
	}
	if cold, warm := parsedOf(t, cfg, 3); heldTo(cold, warm, want) == nil {
		t.Errorf("a reader three times slower parsed %d bytes cold, within the bound of %d", cold, want)
	}
}

// newest is each agent's newest transcript under a Claude folder, by its
// folder, and their bytes together.
type newest struct {
	sizes map[string]int64
	total int64
}

// newestTranscripts is the newest transcript of each project folder under
// claude, by its modified time: the one a snapshot with nothing written
// since its window began reads.
func newestTranscripts(t *testing.T, claude string) newest {
	t.Helper()
	dirs, err := os.ReadDir(filepath.Join(claude, "projects"))
	if err != nil {
		t.Fatal(err)
	}
	out := newest{sizes: map[string]int64{}}
	for _, d := range dirs {
		files, err := os.ReadDir(filepath.Join(claude, "projects", d.Name()))
		if err != nil {
			t.Fatal(err)
		}
		var best os.FileInfo
		for _, f := range files {
			fi, err := f.Info()
			if err != nil {
				t.Fatal(err)
			}
			if filepath.Ext(f.Name()) == ".jsonl" && (best == nil || fi.ModTime().After(best.ModTime())) {
				best = fi
			}
		}
		if best != nil {
			out.sizes[d.Name()] = best.Size()
			out.total += best.Size()
		}
	}
	return out
}

func BenchmarkSnapshot30Sessions30Days(b *testing.B) {
	r := bench(b, 30, 30)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := r.Snapshot(bg, "acme", time.Time{}); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkSnapshotCold(b *testing.B) {
	cfg := benchConfig(b, 30, 30)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := read.New(cfg).Snapshot(bg, "acme", time.Time{}); err != nil {
			b.Fatal(err)
		}
	}
}

// The view says what it does not read, and never that a reader is not
// built when one is: the phase file's (internal/phase) and the spool's
// (internal/facts/spool) are, and only the view does not read them.
//
// What it costs when this fails: a person reading the page's unread list
// looks for a reader to build that is already there.
func TestNoUnreadSaysABuiltReaderIsNotBuilt(t *testing.T) {
	cfg := readtest.Config(t)
	cfg.Dirs.State = t.TempDir()
	events := filepath.Join(cfg.Dirs.State, "acme", "events")
	_ = os.MkdirAll(events, 0o700)
	_ = os.WriteFile(filepath.Join(events, "2026-10-21.jsonl"), nil, 0o600)
	r := read.New(cfg)
	s, err := r.Snapshot(bg, "acme", time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	d, err := r.Agent(bg, "acme", "hub", read.Window{})
	if err != nil {
		t.Fatal(err)
	}
	h, err := r.History(bg, "acme", read.Window{}, "")
	if err != nil {
		t.Fatal(err)
	}
	for what, v := range map[string]any{"snapshot": s, "agent": d, "history": h} {
		b, _ := json.Marshal(v)
		if strings.Contains(string(b), "reader is not built") {
			t.Errorf("the %s says a reader is not built:\n%s", what, b)
		}
	}
}

// hub is bound by its session id, and a second session no
// roster declares, started by hand, works in hub's folder: hub is its own
// session, working, and the other is not hub's, nor is its transcript,
// which sits beside hub's in the same folder.
//
// What it costs when this fails: hub reads "2 sessions match this agent",
// unknown, and the plan starts a second hub; or hub's messages and spend
// carry another session's.
func TestABoundAgentIsItsOwnSessionBesideAnotherInItsFolder(t *testing.T) {
	cfg := readtest.Config(t)
	rec := filepath.Join(cfg.ClaudeDir, "sessions", "4303.json")
	b, err := os.ReadFile(rec)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rec, []byte(strings.Replace(string(b), "/elsewhere/scratch", "/acme-home/agents/hub", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(cfg.ClaudeDir, "projects", "-acme-home-agents-hub")
	tx, err := os.ReadFile(filepath.Join(dir, "11111111-1111-4111-8111-111111111111.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	other := strings.ReplaceAll(string(tx), "11111111-1111-4111-8111-111111111111", "44444444-4444-4444-8444-444444444444")
	if err := os.WriteFile(filepath.Join(dir, "44444444-4444-4444-8444-444444444444.jsonl"), []byte(other), 0o600); err != nil {
		t.Fatal(err)
	}
	pid := 4101
	if err := bound.Write(cfg.Dirs, state.Binding{Project: "acme", Agent: "hub", SessionID: "11111111-1111-4111-8111-111111111111", PID: &pid}); err != nil {
		t.Fatal(err)
	}
	r := read.New(cfg)
	s, err := r.Snapshot(bg, "acme", time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if hub := agents(t, s)["hub"]; hub.State != "working" {
		t.Errorf("hub is %q (%s), want working", hub.State, hub.Why)
	}
	d, err := r.Agent(bg, "acme", "hub", read.Window{})
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Messages) != 5 {
		t.Errorf("hub has %d messages, want its own 5", len(d.Messages))
	}
}
