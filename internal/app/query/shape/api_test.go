package api

// The contract's shapes, held as golden files: testdata/<name>.json is what
// each route answers for the made-up project acme. A shape that changes
// fails here, and SKEIN_GOLDEN=write go test ./internal/app/query/shape/ (make
// goldens) writes them again, so a change to the contract is a reviewed
// change to these files.

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/machine"
)

// TestMain keeps the run's environment out of the tests: only make's
// switches pass, and the tests have a HOME of their own.
func TestMain(m *testing.M) {
	machine.Wire() // the config files' reader, as cmd/skein wires it (wire_dirs.go)
	code, err := testkit.Main(m, testkit.Keep("SKEIN_GOLDEN", "SKEIN_SCREENS", "SKEIN_BENCH", "SKEIN_R7_ROSTER"), testkit.SelfOnPath("skein"))
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}

var at = time.Date(2026, 10, 21, 13, 0, 0, 0, time.UTC)

func ptr[T any](v T) *T { return &v }

func acme(t *testing.T) *roster.Formation {
	t.Helper()
	f, err := rostertree.LoadRoster(paths.Dirs{}, filepath.Join("..", "..", "..", "app", "rostertree", "testdata", "acme.toml"))
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// samples are one of every shape, for acme. The roster's part is read from
// the fixture through Roster; the rest is made up.
func samples(t *testing.T) map[string]any {
	t.Helper()
	snap := Roster(acme(t))
	snap.At, snap.Live = at, true
	snap.Phase = &Phase{Name: "building", Since: ptr(at.Add(-50 * time.Hour)), Source: FromGit}
	hub := &snap.Agents[0]
	hub.State, hub.Why, hub.Since = "working", "", ptr(at.Add(-12*time.Minute))
	hub.Responsibility = ptr("You own delivery: tickets, dispatch through the leads, verify.")
	hub.Assignment = &Assignment{Ticket: "acme#12", By: "operator", At: at.Add(-3 * time.Hour), Via: "skein assign", Source: FromRunLog}
	hub.Account = ptr("claude:work")
	hub.Context.Used, hub.Context.Compactions, hub.Context.Source = ptr(161_000), ptr(1), FromTranscript
	hub.Heartbeat = ptr(1.4)
	hub.Doing = &Doing{Tool: "SendMessage", Target: "shop-lead", Since: at.Add(-20 * time.Second), Source: FromHook}
	hub.Open = Open{RemoteControl: ptr("acme hub")}
	hub.Git = &Worktree{Branch: "main", Dirty: ptr(0), Unpushed: ptr(0), Source: FromGit}
	hub.Background = &BackgroundCount{Shells: 1, Subagents: 1, Source: FromHook}
	hub.Work = []Background{{Kind: "shell", What: "go test ./...", Status: "running", Start: at.Add(-3 * time.Minute)},
		{Kind: "subagent", Type: "Explore", What: "where the queue is read", Status: "done", Start: at.Add(-20 * time.Minute), End: ptr(at.Add(-15 * time.Minute)), Tokens: ptr(int64(41_000))}}
	hub.Session = ptr("0f3a9c21")
	hub.Title, hub.Task = ptr("Hub"), ptr("routing the night queue")
	hub.Turns = []int{0, 1, 3, 2, 4, 1}
	hub.Today = &TokenCount{Input: 220_000, Output: 1_210_000, CacheRead: 98_000_000, CacheWrite: 60_000}
	hub.Annotations = []Annotation{{Kind: "rate", Short: "limit", Text: "rate limit until 13:20 (claude:work, the 5-hour limit)", From: at.Add(-2 * time.Minute), To: ptr(at.Add(20 * time.Minute))}}
	hub.Card = &RoleCard{Name: "orchestrator", URL: ptr("https://example.com/roles/orchestrator.md"), Owns: ptr("the hub: shares, leads, the operator page")}
	hub.Ports = []Port{{Port: "5432", What: "postgres"}}
	hub.DiskBytes, hub.NetKBps = ptr(int64(812<<20)), ptr(140.0)
	hub.Usage = &Usage{MemMean: ptr(int64(410 << 20)), MemP95: ptr(int64(620 << 20)), MemPeak: ptr(int64(910 << 20)), CPUMean: ptr(3.0), CPUP95: ptr(21.0), Samples: 360, Source: FromProc}
	snap.Agents = append(snap.Agents, Agent{Name: "scout-3f2a", Role: "scout", ReportsTo: "builder-2", Kind: "throwaway", Spawner: "builder-2",
		State: "working", Since: ptr(at.Add(-4 * time.Minute)), Open: Open{}},
		Agent{Name: "builder-2/Explore", Role: "subagent", ReportsTo: "builder-2", Kind: "subagent", Parent: "builder-2", State: "working", Open: Open{}})
	snap.Outside = []Outside{{Label: "tidy · reviewer", Project: "tidy", Agent: "reviewer", State: "idle"}}
	snap.NeedsYou = []NeedsYou{
		{Project: "acme", Agent: "shop-lead", Kind: "waiting", Since: ptr(at.Add(-6 * time.Minute)), What: "a permission for Bash(gh pr merge)", Headline: "shop-lead is waiting on you"},
		{Project: "acme", Kind: "notices", Since: new(at.Add(-24 * time.Minute)), What: "3 since 12:36. The last try, at 12:55: the ntfy channel answered 502 Bad Gateway.", Headline: "Notices to you are not getting through", Title: "Your notices"},
		{Project: "acme", Agent: "builder-2", Kind: "stopped", Since: ptr(at.Add(-40 * time.Minute)), What: "stopped unexpectedly", Dirty: ptr(3), Unpushed: ptr(1)},
	}
	snap.Events = []Event{{At: at.Add(-4 * time.Minute), Agent: "scout-3f2a", Kind: "start", What: "started by builder-2", Source: FromHook}}
	snap.MCP = []MCPServer{{Server: "github", Source: "user", Calls: 41, Errors: 2, Last: at.Add(-time.Minute),
		Tools: []MCPTool{{Tool: "get_pull_request", Calls: 30, Errors: 0, Last: at.Add(-time.Minute)}, {Tool: "create_issue", Calls: 11, Errors: 2, Last: at.Add(-time.Hour)}}}}
	snap.Usage = &Usage{MemMean: ptr(int64(2600 << 20)), Samples: 1080, Source: FromProc}
	snap.Sources = []Source{FromRoster, FromHook, FromTranscript, FromProc}
	snap.Unread = []Unread{{What: "builder-2's worktree", Source: FromGit, Why: "the folder is not there"}}

	home := Home{Schema: Schema, At: at,
		Machine: Machine{Running: 4, Cap: ptr(12), Config: "read", ConfigFile: "~/.config/skein/machine.toml", Pressure: "normal", RAMBytes: 64 << 30, Cores: 10, UsedBytes: ptr(int64(21 << 30)),
			SwapBytes: new(int64(0)), CPUPct: new(12.5), Rest: &Usage{MemP95: new(int64(12 << 30)), Samples: 360, Source: FromMachine},
			UnreadSlots: []UnreadSlot{{Queue: "heavy-test", Slot: 1, Why: "its holder's note could not be read"}}, Source: FromMachine},
		SwitchPct: ptr(90.0),
		Accounts: []Account{{Name: "claude:work", SessionPct: new(71.0), WeekPct: new(48.0), SessionReset: new(at.Add(2 * time.Hour)), ReadAt: new(at.Add(-time.Minute)), Active: true, Source: FromAccounts,
			Scoped: []ScopedWindow{{Name: "plan-a", Pct: new(97.0), Reset: new(at.Add(48 * time.Hour))}, {Name: "plan-b"}}},
			{Name: "claude:personal", Source: FromAccounts, Scoped: []ScopedWindow{}, ScopedUnread: new("the scoped windows are not a list of windows")}},
		Projects: []ProjectSummary{{Name: "acme", Path: "/p/acme/", Status: "ok", Phase: snap.Phase, Running: 3, Total: 3, NeedsYou: 3, Failed: 1, Queued: new(0), Off: new(0),
			Heartbeat: ptr(2.1), TokensToday: ptr(int64(1_840_000)), LastActivity: ptr(at.Add(-20 * time.Second)), Accounts: []string{"claude:work"}, Resources: snap.Usage},
			{Name: "tidy", Path: "/p/tidy/", Status: "missing", Accounts: []string{}}},
		NeedsYou: snap.NeedsYou,
		Unread:   []Unread{{What: "claude:personal's limits", Source: FromAccounts, Why: "the account switcher did not answer"}}}

	detail := AgentDetail{Schema: Schema, Project: "acme", From: at.Add(-time.Hour), To: at, Agent: *hub,
		Steps:     []Step{{At: at.Add(-20 * time.Second), Tool: "SendMessage", Target: "shop-lead", OK: ptr(true), Millis: ptr(int64(140))}},
		Lifecycle: []Event{{At: at.Add(-3 * time.Hour), Agent: "hub", Kind: "start", What: "started by skein fleet start", Source: FromRunLog}},
		Tokens: Tokens{Window: &TokenCount{Input: 12_000, Output: 3_400, CacheRead: 410_000, CacheWrite: 9_000}, Today: nil,
			Buckets: []TokenBucket{{Start: at.Add(-time.Hour), Tokens: TokenCount{Input: 12_000, Output: 3_400}}}, Source: FromTranscript},
		LeftOff: &NowLine{Text: "NOW (hub): acme#12, the leads have their queues", At: at.Add(-2 * time.Hour), Source: FromGit},
		Messages: []Message{{At: at.Add(-90 * time.Second), From: "hub", To: "shop-lead", Text: ptr("ship #41 when green"), Summary: ptr("ship #41"), Provenance: "both", Delivered: ptr(true), Cost: ptr(1200)},
			{At: at.Add(-30 * time.Second), From: "tidy · reviewer", To: "hub", Text: nil, Provenance: "received", Outside: true}},
		MCP:        snap.MCP,
		Background: []Background{{Kind: "shell", What: "go test ./...", Status: "running", Start: at.Add(-3 * time.Minute)}},
		Process: []Process{{PID: 4101, Name: "claude", Kind: "runtime", Bytes: ptr(int64(380 << 20)), RSS: ptr(int64(520 << 20)), CPU: ptr(4.2)},
			{PID: 4188, Name: "node", Kind: "mcp", Bytes: ptr(int64(60 << 20)), RSS: nil, CPU: nil}},
		Unread: []Unread{{What: "tokens today", Source: FromTranscript, Why: "the transcript is past cleanupPeriodDays"}}}

	hist := History{Schema: Schema, Project: "acme", From: at.Add(-2 * time.Hour), To: at, Bucket: "hour",
		Buckets: []Bucket{{Start: at.Add(-2 * time.Hour), Sources: []Source{}, States: map[string]int{}},
			{Start: at.Add(-time.Hour), Sources: []Source{FromHook, FromTranscript}, States: map[string]int{"working": 2, "idle": 1}, Messages: 14, Turns: 120,
				Tokens: &TokenCount{Input: 40_000, Output: 9_000}, Usage: snap.Usage}},
		Events: snap.Events, Range: Range{Spool: ptr(at.Add(-10 * 24 * time.Hour)), Transcript: ptr(at.Add(-30 * 24 * time.Hour))},
		Unread: []Unread{{What: "the states at each bucket's end", Source: FromHook, Why: "the hook events by bucket are not read (G-638)"}}}

	rel := Relations{Schema: Schema, Agent: "builder-2", From: at.Add(-time.Hour), To: at, Chain: []string{"shop-lead", "hub", "operator"},
		Reports: []string{}, Spawned: []string{"scout-3f2a", "builder-2/Explore"}, Messaged: []string{"shop-lead", "tidy · reviewer"}}

	capy := Capacity{Schema: Schema, Profile: Profile{Name: "mini", RAM: 64 << 30, Cores: 10, Reserve: 12 << 30, Headroom: 0.15, Swap: "none"},
		Profiles:   []ProfileChoice{{Name: "mini", Title: "a desk machine, 64 GB", RAM: ptr(int64(64 << 30))}, {Name: "custom", Title: "Custom size"}},
		Duplicates: []Duplicate{{Server: "github", Count: 3, Bytes: ptr(int64(240 << 20)), SaveBytes: ptr(int64(160 << 20))}},
		Usable:     47_458_000_000, Binds: "memory", Cap: ptr(18), Unread: []Unread{},
		Roles: []RoleCost{{Role: "builder", Agents: 9, Usage: Usage{MemP95: ptr(int64(290 << 20)), CPUMean: ptr(4.0), Samples: 61_410, Source: FromProc}}},
		Fits:  []RoleCount{{Role: "orchestrator", Count: 1}, {Role: "lead", Count: 3}, {Role: "builder", Count: 14}}}

	act := Activity{Schema: Schema, Project: "acme", From: at.Add(-time.Hour), To: at, Messages: detail.Messages,
		Agents: []AgentActivity{{Agent: "hub", Tokens: detail.Tokens.Window, MCP: snap.MCP}, {Agent: "shop-lead", Tokens: nil, MCP: []MCPServer{}}},
		Unread: []Unread{{What: "shop-lead's tokens", Source: FromTranscript, Why: "its transcript could not be read"}}}

	timeline := Timeline{Schema: Schema, Project: "acme", From: at.Add(-2 * time.Hour), To: at,
		Agents: []AgentTimeline{{Agent: *hub, States: []Transition{{At: at.Add(-2 * time.Hour), State: ptr("idle")}, {At: at.Add(-12 * time.Minute), State: ptr("working")}},
			Context: []Reading{{At: at.Add(-2 * time.Hour), Value: ptr(int64(80_000))}, {At: at.Add(-time.Minute), Value: ptr(int64(161_000))}}}},
		Events: snap.Events, Pauses: []Span{{From: at.Add(-90 * time.Minute), To: at.Add(-80 * time.Minute), What: "a short hold"}},
		Gaps: []Span{}, Unread: []Unread{}}
	samples := Samples{Schema: Schema, Project: "acme", Points: []time.Time{at.Add(-time.Hour), at},
		Agents: []AgentSamples{{Agent: "hub", Samples: []Sample{{}, {CPU: ptr(4.2), Bytes: ptr(int64(440 << 20)), Processes: ptr(2), Tree: detail.Process}}}},
		Unread: []Unread{{What: "the first sample", Source: FromProc, Why: "skein was not sampling then"}}}

	return map[string]any{
		"activity": act,
		"timeline": timeline,
		"samples":  samples,
		"health":   Health{Name: "skein", Version: "v0.1.0", Schema: Schema},
		"home":     home,
		"registry": Registry{Schema: Schema, Projects: []Registered{{Name: "acme", Path: "/p/acme/", Status: "ok"}, {Name: "tidy", Path: "/p/tidy/", Status: "missing"}},
			Machine: Layout{Cap: ptr(12), Config: ConfigRead, ConfigFile: "~/.config/skein/machine.toml", Memory: true, CPU: true, Accounts: []string{"claude:work", "claude:personal"}}},
		"snapshot":  snap,
		"agent":     detail,
		"history":   hist,
		"relations": rel,
		"capacity":  capy,
		"change":    Change{Schema: Schema, Project: "acme", At: at, What: "agent", Agent: "hub"},
		"error":     Error{Schema: Schema, Error: "no fleet tidy is served here"},
	}
}

// What it costs when this fails: the page reads a shape the server no longer
// answers, and shows a blank where a number was.
func TestEveryShapeIsItsGoldenFile(t *testing.T) {
	s := samples(t)
	if len(s) < 12 {
		t.Fatalf("%d shapes", len(s))
	}
	for name, v := range s {
		var b bytes.Buffer
		if err := Encode(&b, "", v); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join("testdata", name+".json")
		if os.Getenv("SKEIN_GOLDEN") == "write" {
			if err := os.WriteFile(path, b.Bytes(), 0o644); err != nil { //nolint:gosec // a fixture in the repository
				t.Fatal(err)
			}
			continue
		}
		want, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(b.Bytes(), want) {
			t.Errorf("testdata/%s.json is not what the contract encodes now: run make goldens and read the diff", name)
		}
	}
}

// Every golden file reads back into its type with no field left over, and
// the same: the files and the types are one contract, not two.
func TestEveryGoldenFileReadsBackIntoItsType(t *testing.T) {
	for name, v := range samples(t) {
		b, err := os.ReadFile(filepath.Join("testdata", name+".json"))
		if err != nil {
			t.Fatal(err)
		}
		got := reflect.New(reflect.TypeOf(v))
		dec := json.NewDecoder(bytes.NewReader(b))
		dec.DisallowUnknownFields()
		if err := dec.Decode(got.Interface()); err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		again, _ := json.Marshal(got.Elem().Interface())
		orig, _ := json.Marshal(v)
		if !bytes.Equal(again, orig) {
			t.Errorf("%s does not read back as it was written", name)
		}
	}
}

// In the contract, a number nobody read is null, never 0. Every number
// field is a pointer, except the ones that are counts of what was read
// (samples, calls, agents) or the roster's own (limit, share, cap), named
// here.
func TestAnUnreadNumberIsNullNeverZero(t *testing.T) {
	counted := map[string]bool{
		"Schema": true, "Running": true, "Total": true, "NeedsYou": true, "Failed": true, "RAMBytes": true, "Cores": true,
		"Share": true, "Limit": true, "Calls": true, "Errors": true, "Samples": true, "PID": true, "Messages": true, "Turns": true,
		"Usable": true, "Cap": true, "Count": true, "Agents": true, "RAM": true, "Reserve": true, "Headroom": true,
		"Input": true, "Output": true, "CacheRead": true, "CacheWrite": true,
		"Shells": true, "Monitors": true, "Workflows": true, "Subagents": true,
		"Slot": true, // a held slot's number, its file's name: never unread
	}
	seen := 0
	for _, v := range samples(t) {
		walkNumbers(t, reflect.TypeOf(v), map[reflect.Type]bool{}, func(owner, field string, k reflect.Kind) {
			seen++
			if !counted[field] {
				t.Errorf("%s.%s is a bare %s: a reading nobody took would show as 0", owner, field, k)
			}
		})
	}
	if seen == 0 {
		t.Fatal("no number fields were found, so this checked nothing")
	}
	var b bytes.Buffer
	if err := Encode(&b, "", Agent{Name: "hub"}); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"heartbeat": null`, `"context": null`, `"account": null`} {
		if !strings.Contains(b.String(), key) {
			t.Errorf("an agent with nothing read lacks %s:\n%s", key, b.String())
		}
	}
}

func walkNumbers(t *testing.T, typ reflect.Type, seen map[reflect.Type]bool, found func(owner, field string, k reflect.Kind)) {
	t.Helper()
	for typ.Kind() == reflect.Pointer || typ.Kind() == reflect.Slice || typ.Kind() == reflect.Map {
		typ = typ.Elem()
	}
	if typ.Kind() != reflect.Struct || seen[typ] || typ == reflect.TypeOf(time.Time{}) {
		return
	}
	seen[typ] = true
	for i := range typ.NumField() {
		f := typ.Field(i)
		switch f.Type.Kind() {
		case reflect.Int, reflect.Int64, reflect.Float64:
			found(typ.Name(), f.Name, f.Type.Kind())
		default:
			walkNumbers(t, f.Type, seen, found)
		}
	}
}

var lowerCamel = regexp.MustCompile(`^[a-z][a-zA-Z0-9]*$`)

// Every key is lower camel case, as the scaffold's status --json is, and
// every route is under /api but the pages and /healthz.
func TestTheKeysAndRoutesKeepOneStyle(t *testing.T) {
	keys := 0
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, e := range x {
				keys++
				if !lowerCamel.MatchString(k) && !strings.Contains(k, " ") {
					t.Errorf("key %q is not lower camel case", k)
				}
				walk(e)
			}
		case []any:
			for _, e := range x {
				walk(e)
			}
		}
	}
	for _, v := range samples(t) {
		b, _ := json.Marshal(v)
		var m any
		_ = json.Unmarshal(b, &m)
		walk(m)
	}
	if keys < 100 {
		t.Fatalf("%d keys", keys)
	}
	for _, r := range []string{RouteProjects, RouteSnapshot, RouteAgent, RouteHistory, RouteRelations, RouteActivity, RouteTimeline, RouteSamples, RouteCapacity, RouteEvents} {
		if !strings.HasPrefix(r, "/api/") {
			t.Errorf("%s is not under /api/", r)
		}
	}
}

// A change is one server-sent event, and a reader parses its data line.
func TestAChangeIsOneServerSentEvent(t *testing.T) {
	var b bytes.Buffer
	if err := WriteChange(&b, "", Change{Project: "acme", At: at, What: "snapshot"}); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(b.String(), "\n")
	if len(lines) != 4 || lines[0] != "event: change" || !strings.HasPrefix(lines[1], "data: {") || lines[2] != "" {
		t.Fatalf("%q", b.String())
	}
	var c Change
	if err := json.Unmarshal([]byte(strings.TrimPrefix(lines[1], "data: ")), &c); err != nil || c.Project != "acme" {
		t.Errorf("%+v %v", c, err)
	}
}

// The roster's part of a snapshot is every declared agent, unknown until a
// reader says otherwise, never idle, with the context the roster gives.
func TestTheRosterAloneGivesUnknownAgents(t *testing.T) {
	s := Roster(acme(t))
	if len(s.Agents) != 3 || len(s.Teams) != 2 {
		t.Fatalf("%d agents, %d teams", len(s.Agents), len(s.Teams))
	}
	for _, a := range s.Agents {
		if a.State != "unknown" || a.Why == "" || a.Kind != "declared" {
			t.Errorf("%s: %s (%q) %s", a.Name, a.State, a.Why, a.Kind)
		}
	}
	if s.Agents[0].Context == nil || s.Agents[0].Context.Limit != 400_000 || s.Agents[0].Context.Used != nil {
		t.Errorf("the hub's context %+v", s.Agents[0].Context)
	}
	if len(s.Unread) == 0 {
		t.Error("a snapshot from the roster alone does not say what it did not read")
	}
}

// Every shape a route answers carries the contract's schema at its top, an
// event and an Error included, so a page can tell a server it cannot read
// before it reads one. WriteChange sets it, so a
// caller that forgets it still sends it.
//
// What it costs when this fails: a page built for schema 1 reads a schema 2
// answer as if it were its own, and shows wrong numbers without a word.
func TestEveryShapeCarriesTheSchema(t *testing.T) {
	for name, v := range samples(t) {
		var m map[string]any
		var b bytes.Buffer
		if err := Encode(&b, "", v); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(b.Bytes(), &m); err != nil {
			t.Fatal(err)
		}
		if got, ok := m["schema"].(float64); !ok || int(got) != Schema {
			t.Errorf("%s has no schema %d at its top: %v", name, Schema, m["schema"])
		}
	}
	var b bytes.Buffer
	if err := WriteChange(&b, "", Change{Project: "acme", What: "snapshot"}); err != nil || !strings.Contains(b.String(), `"schema":1`) {
		t.Errorf("an event without its schema: %q %v", b.String(), err)
	}
}

// The roster's agents carry the model, effort and context their own
// agents/<name>.toml sets.
//
// What it costs when this fails: the view's roster shows no model, effort
// or context for an agent that sets them.
func TestTheRosterCarriesEachAgentsOwnFile(t *testing.T) {
	t.Parallel()
	f, err := rostertree.LoadRoster(paths.Dirs{}, filepath.Join("..", "..", "..", "app", "rostertree", "testdata", "acme.toml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range Roster(f).Agents {
		if a.Name != "hub" {
			continue
		}
		if a.Model != "opus" || a.Effort != "high" || a.Context == nil || a.Context.Limit != 400_000 {
			t.Errorf("hub is %q, %q, %+v, not agents/hub.toml's", a.Model, a.Effort, a.Context)
		}
		return
	}
	t.Fatal("the roster has no hub")
}
