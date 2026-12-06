package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/birdtable/skein/internal/formation"
)

// Encode writes v as the server answers it: indented JSON and a newline,
// with home, the person's home folder, written ~ (Unhome).
func Encode(w io.Writer, home string, v any) error {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return err
	}
	_, err := w.Write(Unhome(home, b.Bytes()))
	return err
}

// ChangeEvent is the name of the server-sent event a Change is.
const ChangeEvent = "change"

// WriteChange writes c as one server-sent event, named change, with home
// written ~.
func WriteChange(w io.Writer, home string, c Change) error {
	b, err := ChangeData(home, c)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ChangeEvent, b)
	return err
}

// ChangeData is c as its event's data: one line of JSON with its schema,
// home written ~.
func ChangeData(home string, c Change) ([]byte, error) {
	c.Schema = Schema
	b, err := json.Marshal(c)
	if err != nil {
		return nil, err
	}
	return Unhome(home, b), nil
}

// Unhome is an answer with every path under home, the person's home folder
// as skein read it at its start (#3455), written from ~:
// /Users/<name>/.config/skein/machine.toml is ~/.config/skein/machine.toml, so
// no answer, error or unread reason carries the person's user name. In
// one place, the encoder, so a reader's message cannot forget it. An
// empty home changes nothing.
func Unhome(home string, b []byte) []byte {
	h := strings.TrimRight(home, "/")
	if h == "" || !strings.Contains(string(b), h) {
		return b
	}
	b = bytes.ReplaceAll(b, []byte(h+"/"), []byte("~/"))
	return bytes.ReplaceAll(b, []byte(h+`"`), []byte(`~"`))
}

// Roster is a project's snapshot as far as its roster alone says: the
// teams and every declared agent, each unknown until a reader fills its
// state in. It is the one part of the contract built from what skein reads
// today.
func Roster(f *formation.Formation) Snapshot {
	s := Snapshot{Schema: Schema, Project: f.Project, Teams: []Team{}, Agents: []Agent{}, Outside: []Outside{},
		NeedsYou: []NeedsYou{}, Events: []Event{}, MCP: []MCPServer{}, Sources: []Source{FromRoster},
		Unread: []Unread{{What: "every agent's state", Source: FromHook, Why: "the roster says none: the hook events, the list and the records do"}}}
	names := make([]string, 0, len(f.Teams))
	for n := range f.Teams {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		s.Teams = append(s.Teams, Team{Name: n, Lead: f.Teams[n].Lead, Share: f.Teams[n].Share})
	}
	for _, a := range f.Agents {
		ag := Agent{Name: a.Name, Role: a.Role, Team: a.Team, ReportsTo: a.Parent(), Kind: "declared",
			State: "unknown", Why: "the hook events by time are not read", Model: a.Model, Effort: a.Effort}
		if a.OnDemand() {
			ag.Desired = "on demand"
		}
		if a.Summary != "" {
			ag.Responsibility = &a.Summary
		}
		if a.Context > 0 {
			ag.Context = &Context{Limit: a.Context, Source: FromRoster}
		}
		s.Agents = append(s.Agents, ag)
	}
	return s
}
