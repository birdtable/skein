package read_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/account"
	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/adapters/runtime/claude"
	"github.com/birdtable/skein/internal/app/bound"
	api "github.com/birdtable/skein/internal/app/query/shape"
	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/tooling/readtest"
	"github.com/birdtable/skein/internal/view/read"
)

// Two accounts' homes and one that will not read: the default home's list
// fails, so its records answer; the work home's list holds builder-2,
// waiting, and its transcripts are in that home's projects/. Each agent
// names its home and its account by label, the waiting one says why, the
// sources say both list and record, and the lost home is unread, by label
// and without its path.
//
// What it costs when this fails: an agent on a second account is unknown
// with its transcripts unread, or a person's user name leaves the machine
// in an unread line.
func TestTheViewReadsEveryHome(t *testing.T) {
	cfg := readtest.Config(t)
	work := t.TempDir()
	from := filepath.Join(cfg.ClaudeDir, "projects", "-acme-home-agents-builder-2")
	if err := readtest.Copy(from, filepath.Join(work, "projects", "-acme-home-agents-builder-2")); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(from); err != nil {
		t.Fatal(err)
	}
	lost := filepath.Join(work, "lost-home-of-someone")
	cfg.Homes = []account.Home{
		{Label: "default", Dir: cfg.ClaudeDir, Switched: true},
		{Label: "work", Dir: work, Account: 3},
		{Label: "spare", Dir: lost, Err: &os.PathError{Op: "stat", Path: lost, Err: os.ErrNotExist}},
	}
	homes, unreadHomes := claude.HomesOf(cfg.Homes)
	run := func(_ context.Context, c claude.Call) ([]byte, error) {
		if c.ConfigDir == work {
			return []byte(`[{"sessionId":"55555555-5555-4555-8555-555555555555","pid":4303,"cwd":"/acme-home/agents/builder-2","kind":"interactive","status":"waiting","waitingFor":"input needed","startedAt":1792580000000}]`), nil
		}
		return nil, errors.New("claude agents --json: exit status 1")
	}
	cfg.Sessions = func(ctx context.Context) claude.Listing {
		l := claude.List(ctx, run, proc.Alive, homes)
		l.Unread = append(unreadHomes, l.Unread...)
		return l
	}
	s, err := read.New(cfg).Snapshot(context.Background(), "acme", time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	a := agents(t, s)
	b2, hub := a["builder-2"], a["hub"]
	if b2.State != "waiting on you" || !slices.Contains(b2.Annotate, "input needed") || deref(b2.Home) != "work" || deref(b2.Account) != "account-3" {
		t.Errorf("builder-2: %s %v home %v account %v (%s)", b2.State, b2.Annotate, deref(b2.Home), deref(b2.Account), b2.Why)
	}
	if b2.Context == nil || b2.Context.Used == nil {
		t.Errorf("builder-2's transcripts in the work home were not read: %+v", b2.Context)
	}
	if hub.State != "working" || deref(hub.Home) != "default" || deref(hub.Account) != "work" {
		t.Errorf("hub: %s home %v account %v", hub.State, deref(hub.Home), deref(hub.Account))
	}
	if !slices.Contains(s.Sources, api.FromList) || !slices.Contains(s.Sources, api.FromRecord) {
		t.Errorf("sources: %v", s.Sources)
	}
	var lines []string
	for _, u := range s.Unread {
		if u.Source == api.FromList {
			lines = append(lines, u.Why)
		}
	}
	joined := strings.Join(lines, "\n")
	if !strings.Contains(joined, "spare: the config home could not be read") || !strings.Contains(joined, "default: claude agents --json") || strings.Contains(joined, lost) {
		t.Errorf("unread: %v", lines)
	}
}

func deref(p *string) string {
	if p == nil {
		return "<nil>"
	}
	return *p
}

// The window's cap is cleanupPeriodDays of the agent's own home, not
// the default's. builder-2 runs in the work home, which keeps transcripts 60
// days: 45 days is answered for it and refused for hub, which runs in the
// default home that keeps the default 30.
//
// What it costs when this fails: an agent on another licence is capped by
// a setting of a home it does not run in.
func TestTheWindowIsCappedByTheAgentsOwnHome(t *testing.T) {
	cfg := readtest.Config(t)
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "settings.json"), []byte(`{"cleanupPeriodDays":60}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg.Homes = []account.Home{{Label: "default", Dir: cfg.ClaudeDir}, {Label: "work", Dir: work}}
	if err := bound.Write(t.Context(), cfg.Dirs, state.Binding{Project: "acme", Agent: "builder-2", SessionID: "55555555-5555-4555-8555-555555555555", Home: "work"}); err != nil {
		t.Fatal(err)
	}
	r := read.New(cfg)
	bg := context.Background()
	win := read.Window{From: readtest.Now.AddDate(0, 0, -45), To: readtest.Now}
	if _, err := r.Agent(bg, "acme", "builder-2", win); err != nil {
		t.Errorf("45 days on a home that keeps 60: %v", err)
	}
	if _, err := r.Agent(bg, "acme", "hub", win); !errors.Is(err, read.ErrBadRequest) || !strings.Contains(err.Error(), "at most 30 days") {
		t.Errorf("45 days on the default home: %v", err)
	}
}

// The homes are found again while the view runs. A home made after
// the reader started, here work with a 60-day cleanupPeriodDays that an
// agent's binding names, is read in the next answer once the cache window
// has passed; within the window an unchanged machine is not walked again,
// and the finding is shared.
//
// What it costs when this fails: a new cswap run profile's agents are read
// from the wrong home until skein view restarts, or every poll walks every
// home on the machine.
func TestHomesAppear(t *testing.T) {
	cfg := readtest.Config(t)
	work := t.TempDir()
	now := readtest.Now
	finds := 0
	made := false
	f := &read.HomeFinder{TTL: read.HomesTTL, Now: func() time.Time { return now }, Find: func() []account.Home {
		finds++
		hs := []account.Home{{Label: "default", Dir: cfg.ClaudeDir}}
		if made {
			hs = append(hs, account.Home{Label: "work", Dir: work})
		}
		return hs
	}}
	cfg.FindHomes = f.Homes
	if err := bound.Write(t.Context(), cfg.Dirs, state.Binding{Project: "acme", Agent: "builder-2", SessionID: "55555555-5555-4555-8555-555555555555", Home: "work"}); err != nil {
		t.Fatal(err)
	}
	r := read.New(cfg)
	bg := context.Background()
	win := read.Window{From: readtest.Now.AddDate(0, 0, -45), To: readtest.Now}
	if _, err := r.Agent(bg, "acme", "builder-2", win); !errors.Is(err, read.ErrBadRequest) {
		t.Fatalf("before work is made, its 60 days are not known: %v", err)
	}
	before := finds
	if _, err := r.Agent(bg, "acme", "builder-2", win); !errors.Is(err, read.ErrBadRequest) || finds != before {
		t.Errorf("an unchanged machine within the window was walked again: %d finds, want %d (%v)", finds, before, err)
	}
	if err := os.WriteFile(filepath.Join(work, "settings.json"), []byte(`{"cleanupPeriodDays":60}`), 0o600); err != nil {
		t.Fatal(err)
	}
	made = true
	now = now.Add(read.HomesTTL)
	if _, err := r.Agent(bg, "acme", "builder-2", win); err != nil {
		t.Errorf("the home made while the view ran was not read: %v", err)
	}
	if finds != before+1 {
		t.Errorf("%d finds past the window, want %d", finds, before+1)
	}
}
