// Package usage is the application's questions about tokens: each agent's
// tokens over the day and the week against its ceiling, [budgets]' per_run,
// read from skein-engine's rows, and, with resources, memory and CPU over
// the samples the resource sampler keeps, which is not built and says so
// as a typed value.
package usage

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/config"
	"github.com/birdtable/skein/internal/domain/budget"
	"github.com/birdtable/skein/internal/domain/budget/contract"
	"github.com/birdtable/skein/internal/facts/roster/read"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A NotBuiltError is a question this version cannot answer: the
// command as a person types it.
type NotBuiltError struct {
	Command string
}

func (e *NotBuiltError) Error() string {
	return e.Command + " is not built"
}

// A Ceiling is an agent's per_run as it was read: none where no file sets
// it, and one that could not be read says why in Unread, its Tokens meaning
// nothing: unread, never none and never 0.
type Ceiling struct {
	Tokens int64  `json:"tokens,omitempty"`
	Set    bool   `json:"set"`
	Unread string `json:"unread,omitempty"`
}

// String is the ceiling as a person reads it.
func (c Ceiling) String() string {
	switch {
	case c.Unread != "":
		return "unread (" + c.Unread + ")"
	case !c.Set:
		return "none"
	}
	return strconv.FormatInt(c.Tokens, 10)
}

// Tokens is a window's tokens, and how many calls in it were not read and
// add nothing.
type Tokens struct {
	Tokens      int64 `json:"tokens"`
	UnreadCalls int64 `json:"unread_calls"`
}

// A Row is one agent's tokens over the day and the week, nil where the
// engine's rows were not read, its account and its ceiling, and the day's
// tokens held to the ceiling: ok, warn, past or unread.
type Row struct {
	Agent   string  `json:"agent"`
	Kind    string  `json:"kind,omitempty"`
	Account string  `json:"account,omitempty"`
	Day     *Tokens `json:"day"`
	Week    *Tokens `json:"week"`
	Ceiling Ceiling `json:"ceiling"`
	Verdict string  `json:"verdict"`
	// Skeins is whether skein started the agent: a roster agent or an
	// instance of a declared kind. One it did not has the verdict none.
	Skeins bool   `json:"skeins"`
	Reason string `json:"reason"`
	WarnAt int    `json:"warn_at"`
	budget contract.Budget
	// item is the agent's per_item, and itemUnread why it could not be read.
	item       contract.Budget
	itemUnread string
	// lead is a roster agent's parent, "" for any other.
	lead string
}

// An Item is one agent's tokens on one open work item, held to its
// per_item: ok, warn from warn_at, past, unread, or none for an agent skein
// did not start.
type Item struct {
	Agent       string  `json:"agent"`
	Kind        string  `json:"kind,omitempty"`
	Item        string  `json:"item"`
	Tokens      int64   `json:"tokens"`
	UnreadCalls int64   `json:"unread_calls"`
	Budget      Ceiling `json:"budget"`
	WarnAt      int     `json:"warn_at"`
	// Lead is who the agent reports to, a roster agent's parent; "" for
	// any other, whose lead the roster does not name.
	Lead    string `json:"lead,omitempty"`
	Verdict string `json:"verdict"`
	Reason  string `json:"reason"`
}

// A Report is usage's answer: the windows, a row an agent, the week's
// tokens by kind and the cache's share of its input. Unread is why the
// engine's rows could not be read, "" when they were.
type Report struct {
	Project string            `json:"project"`
	Day     string            `json:"day_window"`
	Week    string            `json:"week_window"`
	To      time.Time         `json:"to"`
	Unread  string            `json:"unread,omitempty"`
	Rows    []Row             `json:"agents"`
	Kinds   []spec.KindTokens `json:"kinds"`
	Cache   []spec.CacheUse   `json:"cache"`
	Items   []Item            `json:"items"`
}

// None is the verdict of an agent skein did not start: it is listed and
// left alone (R2), so it is held to no budget and no one is told of it.
const None contract.Verdict = "none"

// An Ask is what Usage reads: the roster, the engine's read (nil where none
// is wired) and the time it reads up to.
type Ask struct {
	Tree   *config.Tree
	Engine spec.EngineUsage
	Now    time.Time
}

// Usage is each agent's tokens against its ceiling: the roster's agents,
// and any other the engine's rows name, by name. With the engine's rows
// unread every agent's tokens are unread, never 0, and its ceiling is still
// read.
func Usage(ctx context.Context, a Ask) Report {
	project, _ := Budgets(a.Tree, "") // the windows are the project's alone
	day, week := Windows(project)
	r := Report{Project: a.Tree.Formation.Project, Day: Span(day), Week: Span(week), To: a.Now.UTC(),
		Kinds: []spec.KindTokens{}, Cache: []spec.CacheUse{}, Items: []Item{}}
	rows := map[string]*Row{}
	for _, name := range a.Tree.Agents() {
		rows[name] = a.row(name)
	}
	var got spec.FleetUsage
	var err error
	if a.Engine == nil {
		err = errors.New("no skein-engine is wired")
	} else {
		got, err = a.Engine.Usage(ctx, spec.UsageAsk{Project: r.Project, Day: a.Now.Add(-day), Week: a.Now.Add(-week), To: a.Now})
	}
	if err != nil {
		r.Unread = "skein-engine's rows: " + err.Error()
	} else {
		r.Kinds, r.Cache = got.Kinds, got.Cache
		for _, t := range got.Agents {
			row, ok := rows[t.Agent]
			if !ok {
				row = a.row(t.Agent)
				rows[t.Agent] = row
			}
			row.Day = &Tokens{Tokens: t.Day, UnreadCalls: t.DayUnread}
			row.Week = &Tokens{Tokens: t.Week, UnreadCalls: t.WeekUnread}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(rows)) {
		row := rows[name]
		spend := contract.Spend{}
		switch {
		case r.Unread != "":
			spend.Unread = "skein-engine's rows were not read"
		case row.Day == nil:
			row.Day, row.Week = &Tokens{}, &Tokens{} // read, and no call in the week
		case row.Day.UnreadCalls > 0:
			spend.Unread = fmt.Sprintf("%d of the day's calls were not read", row.Day.UnreadCalls)
		}
		if row.Day != nil {
			spend.Used = row.Day.Tokens
		}
		d := budget.Verdict(spend, row.budget)
		switch {
		case !row.Skeins:
			d = contract.Decision{Verdict: None, Reason: "a session skein did not start: listed and left alone"}
		case row.Ceiling.Unread != "":
			d = contract.Decision{Verdict: contract.Unread, Reason: "the ceiling could not be read: " + row.Ceiling.Unread}
		}
		row.Verdict, row.Reason = string(d.Verdict), d.Reason
		r.Rows = append(r.Rows, *row)
	}
	for _, it := range got.Items {
		row, ok := rows[it.Agent]
		if !ok {
			row = a.row(it.Agent)
		}
		r.Items = append(r.Items, itemOf(it, row))
	}
	return r
}

// itemOf is it held to row's per_item.
func itemOf(it spec.ItemTokens, row *Row) Item {
	out := Item{Agent: it.Agent, Kind: row.Kind, Item: it.Item, Tokens: it.Tokens, UnreadCalls: it.UnreadCalls, WarnAt: row.WarnAt, Lead: row.lead}
	if row.item.Limit > 0 {
		out.Budget = Ceiling{Tokens: row.item.Limit, Set: true}
	}
	spend := contract.Spend{Used: it.Tokens}
	if it.UnreadCalls > 0 {
		spend.Unread = fmt.Sprintf("%d of the item's calls were not read", it.UnreadCalls)
	}
	d := budget.Verdict(spend, row.item)
	switch {
	case !row.Skeins:
		d = contract.Decision{Verdict: None, Reason: "a session skein did not start: listed and left alone"}
	case row.itemUnread != "":
		out.Budget = Ceiling{Unread: row.itemUnread}
		d = contract.Decision{Verdict: contract.Unread, Reason: "the item's budget could not be read: " + row.itemUnread}
	}
	out.Verdict, out.Reason = string(d.Verdict), d.Reason
	return out
}

// Span is a window as [budgets] writes it: two days or more of whole days
// as "7d", any other length as Go writes it, its zero minutes and seconds
// left off: "24h", "90m" as "1h30m".
func Span(d time.Duration) string {
	if d > budget.DayWindow && d%budget.DayWindow == 0 {
		return strconv.FormatInt(int64(d/budget.DayWindow), 10) + "d"
	}
	s := d.String()
	if strings.HasSuffix(s, "m0s") {
		s = strings.TrimSuffix(s, "0s")
	}
	if strings.HasSuffix(s, "h0m") {
		s = strings.TrimSuffix(s, "0m")
	}
	return s
}

// instanceName is a name skein run gives an instance: its kind, a dash and
// four hex digits.
var instanceName = regexp.MustCompile(`^([a-z][a-z0-9-]*)-[0-9a-f]{4}$`)

// row is name's row before its tokens: its kind, account and ceiling.
// A roster agent's are its kind's, and so are an instance's of a declared
// kind, named as run names one; any other name is a session skein did not
// start, listed and left alone (R2): its tokens and no ceiling, the verdict
// none.
func (a Ask) row(name string) *Row {
	row := &Row{Agent: name, WarnAt: budget.WarnAt}
	e, err := a.Tree.Resolve(name)
	if err != nil || e.Agent == "" {
		m := instanceName.FindStringSubmatch(name)
		if m == nil || !slices.Contains(a.Tree.Kinds(), m[1]) {
			return row
		}
		e, err = a.Tree.Resolve(m[1])
	}
	row.Skeins = true
	if a, ok := a.Tree.Formation.Agent(name); ok {
		row.lead = a.Parent()
	}
	if err == nil {
		row.Kind, row.Account = e.Kind, e.Account
	}
	b, unread := Budgets(a.Tree, row.Kind)
	if b.WarnAt > 0 {
		row.WarnAt = b.WarnAt
	}
	switch l, set := b.Limits[read.KeyPerRun]; {
	case unread != "":
		row.Ceiling.Unread = unread
	case set:
		row.Ceiling = Ceiling{Tokens: l.Tokens, Set: true}
		row.budget = contract.Budget{Limit: l.Tokens, WarnAt: row.WarnAt}
	}
	row.itemUnread = unread
	if l, set := b.Limits[read.KeyPerItem]; set && unread == "" {
		row.item = contract.Budget{Limit: l.Tokens, WarnAt: row.WarnAt}
	}
	return row
}

// Resources is each agent's, role's and project's memory and CPU over the
// sampler's history. Not built: it answers with a NotBuiltError.
func Resources(context.Context) error {
	return &NotBuiltError{Command: names.Usage + " --resources"}
}

// Leads is items with each Lead the roster names none for filled from
// parent, an instance's the agent that ran it. parent is asked once an agent
// and only of a throwaway's name (instanceName): every other ask is a call to
// the Engine that answers nothing, and an edge row in the machine's record.
func Leads(items []Item, parent func(agent string) (string, bool)) []Item {
	out := slices.Clone(items)
	asked := map[string]string{}
	for i, it := range out {
		if it.Lead != "" || !instanceName.MatchString(it.Agent) {
			continue
		}
		p, ok := asked[it.Agent]
		if !ok {
			p, _ = parent(it.Agent)
			asked[it.Agent] = p
		}
		out[i].Lead = p
	}
	return out
}
