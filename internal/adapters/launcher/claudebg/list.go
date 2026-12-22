package claudebg

// What claude says it hosts, claude agents --json --all, and what the
// launcher reads from it: whether a session is held, and which of skein's
// own records still name a live one.

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// background is the kind of a session claude's supervisor hosts.
const background = "background"

// A session is one entry of claude's list, of the keys the launcher reads.
// A stopped background session is listed with no pid.
type session struct {
	PID       int    `json:"pid"`
	ID        string `json:"id"`
	Cwd       string `json:"cwd"`
	Kind      string `json:"kind"`
	StartedAt int64  `json:"startedAt"`
	SessionID string `json:"sessionId"`
	Name      string `json:"name"`
}

// shortID is how many characters of a session id claude's short id is.
const shortID = 8

// key is the id claude's commands take for s: a background session's short
// id, and "" for a session the supervisor does not host.
func (s session) key() string {
	switch {
	case s.Kind != background:
		return ""
	case s.ID != "":
		return s.ID
	case len(s.SessionID) >= shortID:
		return s.SessionID[:shortID]
	}
	return ""
}

// alive is whether claude lists a process for s.
func (s session) alive() bool { return s.PID > 0 }

// parseList reads what claude agents --json printed.
func parseList(out []byte) ([]session, error) {
	var ss []session
	if err := json.Unmarshal(bytes.TrimSpace(out), &ss); err != nil {
		return nil, fmt.Errorf("claude's session list is not the JSON array it prints: %w", err)
	}
	return ss, nil
}

// runner is l.Run, or spec.Refuse for a launcher given none.
func (l *Launcher) runner() spec.Runner {
	if l.Run == nil {
		return spec.Refuse
	}
	return l.Run
}

// sessions is claude's list now, the stopped background sessions with it.
func (l *Launcher) sessions(ctx context.Context) ([]session, error) {
	out, err := l.runner()(ctx, []string{Name, "agents", "--json", "--all"})
	if err != nil {
		return nil, err
	}
	return parseList(out)
}

// live is the background sessions in ss that claude lists a process for,
// by key.
func live(ss []session) map[string]session {
	out := map[string]session{}
	for _, s := range ss {
		if k := s.key(); k != "" && s.alive() {
			out[k] = s
		}
	}
	return out
}

// handle is the handle of agent's session key, with its session id as the
// launcher's own state where one is known.
func handle(agent, key, sessionID string) spec.Handle {
	if sessionID == "" {
		return spec.NewHandle(Name, agent, key, nil)
	}
	return spec.NewHandle(Name, agent, key, map[string]string{"session_id": sessionID})
}

// State is held while claude lists a process for the session, gone once it
// lists none or no longer lists the session, and unread when the list
// could not be read.
func (l *Launcher) State(ctx context.Context, h spec.Handle) (spec.Holding, spec.Handle, error) {
	if err := spec.CheckHandle(Name, h); err != nil {
		return spec.Holding{}, h, err
	}
	ss, err := l.sessions(ctx)
	if err != nil {
		return spec.Holding{Is: spec.HoldUnread}, h, err
	}
	if s, ok := live(ss)[h.Key]; ok {
		return spec.Holding{Is: spec.HoldHeld}, handle(h.Agent, h.Key, s.SessionID), nil
	}
	return spec.Holding{Is: spec.HoldGone}, h, nil
}

// List is project's records whose session claude still lists as live. A
// project with no record holds nothing, and claude is not asked.
func (l *Launcher) List(ctx context.Context, project string) ([]spec.Handle, error) {
	rs, err := l.records(project)
	if err != nil {
		return nil, err
	}
	if rs = open(rs); len(rs) == 0 {
		return nil, nil
	}
	ss, err := l.sessions(ctx)
	if err != nil {
		return nil, err
	}
	var hs []spec.Handle
	for _, held := range holds(rs, ss) {
		hs = append(hs, held.Handle)
	}
	return hs, nil
}

// holds are the records in rs whose session ss lists as live, each with its
// project.
func holds(rs []record, ss []session) []spec.Labelled {
	running := live(ss)
	var out []spec.Labelled
	for _, r := range rs {
		if s, ok := running[r.ID]; ok {
			out = append(out, spec.Labelled{Project: r.Project, Handle: handle(r.Agent, r.ID, cmp.Or(s.SessionID, r.SessionID))})
		}
	}
	return out
}

// ListAll is every project's sessions skein started, and the background
// sessions it did not, with no project and no agent, each once: the machine
// cap counts both. It is one read of claude's list.
func (l *Launcher) ListAll(ctx context.Context) ([]spec.Labelled, error) {
	rs, err := l.records("")
	if err != nil {
		return nil, err
	}
	ss, err := l.sessions(ctx)
	if err != nil {
		return nil, err
	}
	all := holds(open(rs), ss)
	for _, o := range strangers(open(rs), ss) {
		all = append(all, spec.Labelled{Handle: spec.Handle{Launcher: Name, Key: o.Key, Version: spec.HandleVersion}})
	}
	slices.SortFunc(all, func(a, b spec.Labelled) int { return strings.Compare(a.Handle.Key, b.Handle.Key) })
	return all, nil
}

// ListsAsOne marks ListAll as List's own ask over every project
// (spec.OneAsker): one claude agents, which a round reads once.
func (l *Launcher) ListsAsOne() {}

// strangers are the live background sessions in ss that no record in rs
// names, sorted by key.
func strangers(rs []record, ss []session) []spec.Outside {
	mine := map[string]bool{}
	for _, r := range rs {
		mine[r.ID] = true
	}
	var outs []spec.Outside
	for key, s := range live(ss) {
		if !mine[key] {
			outs = append(outs, spec.Outside{Launcher: Name, Key: key, Name: cmp.Or(s.Name, key)})
		}
	}
	slices.SortFunc(outs, func(a, b spec.Outside) int { return strings.Compare(a.Key, b.Key) })
	return outs
}

// errNoSession is a list that holds no session a start could have made.
var errNoSession = errors.New("claude's list holds no such session")

// find is the newest live background session in ss that is the session id
// sid, or, with no sid, is called name and runs in dir.
func find(ss []session, sid, name, dir string) (session, error) {
	var found []session
	for _, s := range live(ss) {
		switch {
		case sid != "" && s.SessionID == sid:
			return s, nil
		case sid == "" && name != "" && s.Name == name && sameFolder(s.Cwd, dir):
			found = append(found, s)
		}
	}
	if len(found) == 0 {
		return session{}, errNoSession
	}
	return slices.MaxFunc(found, func(a, b session) int { return cmp.Compare(a.StartedAt, b.StartedAt) }), nil
}
