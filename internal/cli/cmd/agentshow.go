package cmd

// skein agent show: what one agent does now, its config, and the last its
// session did. Each part that can't be read says so, and the rest is shown.

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/adapters/account"
	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/app/projectscope"
	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/domain/roster"
	statecontract "github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
	"github.com/birdtable/skein/internal/surfaces/tui"
	"github.com/birdtable/skein/internal/view/read"
)

// AgentShown is skein agent show --json: the config, as it is without a
// status, then the agent's own status, since when it is up, and the last of
// its session, oldest first.
type AgentShown struct {
	roster.Effective
	// Status is null where it could not be read, which statusUnread says.
	Status *AgentStatus `json:"status"`
	// StatusUnread is why status is null, or why its state is unknown.
	StatusUnread string `json:"statusUnread,omitempty"`
	// UpSince is its last start while it runs: null when it doesn't, or when
	// no start is on record.
	UpSince *time.Time `json:"upSince"`
	Log     []string   `json:"log"`
	// LogUnread is why log is empty where it could not be read.
	LogUnread string `json:"logUnread,omitempty"`
}

// AgentShow says one agent of the roster: its status line and since when it is
// up, its config with where each value came from, and the last lines of its
// session. Where its status can't be read it still says the rest, and ends
// failed, as status does.
func AgentShow(ctx context.Context, d paths.Dirs, o ConfigOptions) int {
	t, code := loadTree(d, o.File) //nolint:contextcheck // it reads the roster's files under no context
	if t == nil {
		return code
	}
	if code := refuseNoun(t, o.Agent, false); code != 0 {
		return code
	}
	e, err := t.Resolve(o.Agent)
	if err != nil {
		return ending.As(ending.Usage, ui.Die("%s", err.Error()))
	}
	s := AgentShown{Effective: e, Log: []string{}}
	r, _, _, ended := readSaid(ctx, d, StatusOptions{File: o.File}) // a failure is said as it is read
	switch {
	case ended != 0:
		s.StatusUnread = "the fleet's status could not be read"
	case r.NoList != "":
		s.StatusUnread = r.NoList
	}
	if i := slices.IndexFunc(r.Agents, func(a AgentStatus) bool { return a.Name == o.Agent }); i >= 0 {
		s.Status = &r.Agents[i]
	}
	if s.runs() {
		if up := statusread.LastStart((&appSource{d: d}).starts(t.Formation.Project), o.Agent); !up.IsZero() {
			s.UpSince = &up
		}
	}
	log := sessionLog(ctx, d, t.Formation, o.Agent)
	s.Log, s.LogUnread = append(s.Log, log.Lines...), log.Why
	if o.JSON {
		return max(printJSON(s), s.unreadEnds())
	}
	if s.Status != nil {
		printAgent("", *s.Status)
	} else {
		con.Info("%s", con.Attn(o.Agent+": status unread"))
	}
	con.Info("%s", con.Note(s.facts(fleetNow())))
	con.Log("")
	_, _ = io.WriteString(configOut(), showText(d, t, e)) //nolint:contextcheck,errcheck // it reads the account's files under no context; a stdout that fails has no one to tell
	con.Log("")
	for _, l := range sessionLines(log) {
		con.Log("%s", l)
	}
	if ended != 0 || r.NoList == "" {
		return ended
	}
	return endStatus(ctx, d, false, r.NoList, "claude's session list is unread. ")
}

// sessionLog is the last of what agent's session did, as the app's log screen
// has it. It reads f's own fleet, so a roster nobody registered reads too.
func sessionLog(ctx context.Context, d paths.Dirs, f *roster.Formation, agent string) tui.AgentLog {
	cfg, err := machineReaderConfig(d)
	if err != nil {
		return tui.AgentLog{Why: account.Pathless(err)}
	}
	cfg.Observe, cfg.Projects = observe.Port{}, func() ([]projectscope.Project, error) {
		return []projectscope.Project{{Name: f.Project, File: f.Path(), Status: projectscope.OK, Formation: f}}, nil
	}
	rd := read.New(cfg)
	defer rd.Close()
	a, err := rd.Agent(ctx, f.Project, agent, read.Window{})
	if err != nil {
		return tui.AgentLog{Why: account.Pathless(err)}
	}
	return tui.AgentLog{Read: true, Lines: logOf(a.Steps)}
}

// unreadEnds is the exit code of an agent whose status was not read, or 0.
func (s AgentShown) unreadEnds() int {
	if s.StatusUnread == "" {
		return 0
	}
	return ending.Code(ending.Failed)
}

// runs is whether the agent has a session now, as its status says.
func (s AgentShown) runs() bool {
	return s.Status != nil && statecontract.State(s.Status.State).Running()
}

// unreadWord stands for a value that could not be read.
const unreadWord = "unread"

// facts is since when the agent is up, how full its context is and the account
// it runs on, each unread where it is.
func (s AgentShown) facts(now time.Time) string {
	if s.Status != nil && !s.runs() && s.Status.State != string(statecontract.Unknown) {
		return "not running"
	}
	up, full, on := unreadWord, unreadWord, unreadWord
	if s.UpSince != nil {
		up = s.UpSince.Local().Format("15:04")
		if now.Sub(*s.UpSince) >= 24*time.Hour {
			up = s.UpSince.Local().Format("2 Jan 15:04")
		}
	}
	if a := s.Status; a != nil {
		if a.Context != nil && a.ContextLimit > 0 {
			full = fmt.Sprintf("%d%%", *a.Context*100/a.ContextLimit)
		}
		if a.Account != "" {
			on = a.Account
		}
	}
	return "up since " + up + ", context " + full + ", account " + on
}

// sessionLines is log as agent show prints it, under its heading.
func sessionLines(log tui.AgentLog) []string {
	switch {
	case !log.Read:
		return []string{"its session's last lines: unread: " + strings.TrimSpace(log.Why)}
	case len(log.Lines) == 0:
		return []string{"its session's last lines: none"}
	}
	out := []string{fmt.Sprintf("its session's last %s", plural(len(log.Lines), "line", "lines"))}
	for _, l := range log.Lines {
		out = append(out, "  "+l)
	}
	return out
}
