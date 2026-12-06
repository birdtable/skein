package fact

import (
	"cmp"
	"slices"
	"time"
)

// Past is what the index holds of one file, as a parser resumed from its
// checkpoint takes it: the view's parts of a transcript
// as far as it was read, each from its rows, so the checkpoint holds only
// what a parser needs to go on. Fold is its rule, and the
// index's statements are held to it.
type Past struct {
	Minutes     []Minute
	Steps       []Action // the main thread's newest, oldest first: ID, At, Tool, Target, OK, EndedAt
	Sent        []Sent   // the main thread's newest, oldest first
	Received    []Received
	Compactions []time.Time
	Starts      []time.Time
	MCP         []MCPHour
	Backgrounds []Background
}

// A Minute is what one minute of a file held: its prompts, the main
// thread's calls and tool calls and the tool calls that failed in it, the
// tokens of every call, and the context of the main thread's last call.
type Minute struct {
	At                             time.Time
	Turns, Replies, Tools, Errors  int
	In, Out, CacheRead, CacheWrite int64
	Context                        int64
	HasContext                     bool
}

// A Sent is a message the main thread sent, at its action's time and line.
type Sent struct {
	Message
	At     time.Time
	Offset int64
}

// An MCPHour is one hour's calls of one MCP tool, by the tool's whole name.
type MCPHour struct {
	Hour          time.Time
	Tool          string
	Calls, Errors int
	Last          time.Time
}

// Fold is the Past of the facts one file gave, as the index's rows hold
// them: a call once, with the largest output its lines gave; an action
// once, ended by its result; the newest steps and messages of each. f is
// the whole file's, in the order they were read.
func Fold(f Facts, steps, messages int) Past {
	calls := foldCalls(f.Calls)
	main := mainActions(f.Actions, calls)
	m := minutes{}
	m.calls(f.Calls, calls)
	m.actions(main)
	m.prompts(f.Prompts)
	p := Past{Minutes: m.sorted(), MCP: mcpHours(main), Sent: newest(sends(main, f.Messages), messages),
		Received: newest(received(f.Received), messages), Backgrounds: backgrounds(f.Backgrounds)}
	for _, a := range newest(main, steps) {
		p.Steps = append(p.Steps, Action{ID: a.ID, At: a.At, Tool: a.Tool, Target: a.Target, OK: a.OK, EndedAt: a.EndedAt})
	}
	p.Compactions = times(f.Compactions, func(c Compaction) (int64, time.Time) { return c.Offset, c.At })
	p.Starts = times(f.Starts, func(s Start) (int64, time.Time) { return s.Offset, s.At })
	return p
}

// foldCalls is each call once, by id: its first line's, with the largest
// output a line of it gave.
func foldCalls(cs []Call) map[string]*Call {
	calls := map[string]*Call{}
	for _, c := range cs {
		if k := calls[c.ID]; k != nil {
			k.Out = max(k.Out, c.Out)
			continue
		}
		k := c
		calls[c.ID] = &k
	}
	return calls
}

// mainActions are the main thread's actions, each once and ended by its
// result, in the file's order.
func mainActions(as []Action, calls map[string]*Call) []*Action {
	acts := map[string]*Action{}
	var main []*Action
	for _, a := range as {
		if k := acts[a.ID]; k != nil {
			if a.OK != nil {
				k.OK, k.EndedAt = a.OK, a.EndedAt
			}
			continue
		}
		k := a
		acts[a.ID] = &k
		if c := calls[a.Call]; c != nil && !c.Sidechain {
			main = append(main, &k)
		}
	}
	slices.SortStableFunc(main, func(a, b *Action) int { return cmp.Compare(a.Offset, b.Offset) })
	return main
}

// minutes are a file's minutes as they are folded, by Unix minute.
type minutes map[int64]*folding

// folding is a minute and the line of its last main-thread call.
type folding struct {
	Minute
	last int64
}

func (ms minutes) at(t time.Time) *Minute {
	k := t.Unix() / 60
	if ms[k] == nil {
		ms[k] = &folding{Minute: Minute{At: time.Unix(k*60, 0).UTC()}, last: -1}
	}
	return &ms[k].Minute
}

// calls adds each call once, at its first line's minute: every call's
// tokens, and the main thread's replies and last context.
func (ms minutes) calls(cs []Call, folded map[string]*Call) {
	seen := map[string]bool{}
	for _, c := range cs {
		if seen[c.ID] {
			continue
		}
		seen[c.ID] = true
		k := folded[c.ID]
		m := ms.at(k.At)
		m.In, m.Out, m.CacheRead, m.CacheWrite = m.In+k.In, m.Out+k.Out, m.CacheRead+k.CacheRead, m.CacheWrite+k.Cache5m+k.Cache1h
		if k.Sidechain {
			continue
		}
		m.Replies++
		if e := ms[k.At.Unix()/60]; k.Offset > e.last {
			e.last = k.Offset
			m.Context, m.HasContext = k.In+k.CacheRead+k.Cache5m+k.Cache1h, true
		}
	}
}

// actions adds the main thread's tool calls, at their minute, and those
// that failed, at their result's.
func (ms minutes) actions(main []*Action) {
	for _, a := range main {
		ms.at(a.At).Tools++
		if a.OK != nil && !*a.OK {
			ms.at(a.EndedAt).Errors++
		}
	}
}

// prompts adds each prompt once, a turn.
func (ms minutes) prompts(ps []Prompt) {
	seen := map[string]bool{}
	for _, q := range ps {
		if !seen[q.ID] {
			seen[q.ID] = true
			ms.at(q.At).Turns++
		}
	}
}

func (ms minutes) sorted() []Minute {
	var out []Minute
	for _, m := range ms {
		out = append(out, m.Minute)
	}
	slices.SortFunc(out, func(a, b Minute) int { return a.At.Compare(b.At) })
	return out
}

// mcpHours are the main thread's MCP calls, by hour and tool.
func mcpHours(main []*Action) []MCPHour {
	type key struct {
		hour int64
		tool string
	}
	hours := map[key]*MCPHour{}
	for _, a := range main {
		if a.MCPServer == "" {
			continue
		}
		h := a.At.Truncate(time.Hour)
		k := key{h.Unix(), a.Tool}
		if hours[k] == nil {
			hours[k] = &MCPHour{Hour: h, Tool: a.Tool}
		}
		c := hours[k]
		c.Calls++
		if a.OK != nil && !*a.OK {
			c.Errors++
		}
		if a.At.After(c.Last) {
			c.Last = a.At
		}
	}
	var out []MCPHour
	for _, c := range hours {
		out = append(out, *c)
	}
	slices.SortFunc(out, func(a, b MCPHour) int { return cmp.Or(a.Hour.Compare(b.Hour), cmp.Compare(a.Tool, b.Tool)) })
	return out
}

// sends are the main thread's messages, each as its row keeps it: what a
// later fact of it says fills what an earlier one left empty.
func sends(main []*Action, ms []Message) []Sent {
	msgs := map[string]*Message{}
	for _, m := range ms {
		k := msgs[m.Action]
		if k == nil {
			msgs[m.Action] = &Message{Action: m.Action, ToName: m.ToName, Summary: m.Summary, TextSum: m.TextSum, MsgID: m.MsgID, OK: m.OK, LineBytes: m.LineBytes}
			continue
		}
		k.ToName, k.Summary, k.TextSum, k.MsgID = or(m.ToName, k.ToName), or(m.Summary, k.Summary), or(m.TextSum, k.TextSum), or(m.MsgID, k.MsgID)
		k.LineBytes = max(m.LineBytes, k.LineBytes)
		if m.OK != nil {
			k.OK = m.OK
		}
	}
	var out []Sent
	for _, a := range main {
		if m := msgs[a.ID]; m != nil {
			out = append(out, Sent{Message: *m, At: a.At, Offset: a.Offset})
		}
	}
	return out
}

// received is each message received once, by its line and its place in
// it.
func received(rs []Received) []Received {
	type place struct {
		at  int64
		seq int
	}
	got := map[place]bool{}
	var out []Received
	for _, r := range rs {
		if k := (place{r.Offset, r.Seq}); !got[k] {
			got[k] = true
			out = append(out, r)
		}
	}
	slices.SortStableFunc(out, func(a, b Received) int { return cmp.Or(cmp.Compare(a.Offset, b.Offset), cmp.Compare(a.Seq, b.Seq)) })
	return out
}

// backgrounds are each background once, in the state its newest fact
// gives it, by the line that started it.
func backgrounds(bs []Background) []Background {
	at := map[string]int{}
	var out []Background
	for _, b := range bs {
		i, ok := at[b.Action]
		if !ok {
			at[b.Action] = len(out)
			out = append(out, b)
			continue
		}
		k := &out[i]
		k.EndedAt, k.Status, k.Tokens, k.Async, k.Task = b.EndedAt, b.Status, b.Tokens, b.Async, b.Task
	}
	slices.SortStableFunc(out, func(a, b Background) int { return cmp.Compare(a.Offset, b.Offset) })
	return out
}

// newest is the last n of s, all of it when n is 0 or less.
func newest[T any](s []T, n int) []T {
	if n > 0 && len(s) > n {
		s = s[len(s)-n:]
	}
	return s
}

// or is a, or b when a is "".
func or(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// times are the times of s's lines, each line once, in the file's order.
func times[T any](s []T, of func(T) (int64, time.Time)) []time.Time {
	type line struct {
		off int64
		at  time.Time
	}
	seen := map[int64]bool{}
	var ls []line
	for _, v := range s {
		if o, at := of(v); !seen[o] {
			seen[o] = true
			ls = append(ls, line{o, at})
		}
	}
	slices.SortStableFunc(ls, func(a, b line) int { return cmp.Compare(a.off, b.off) })
	var out []time.Time
	for _, l := range ls {
		out = append(out, l.at)
	}
	return out
}

// Held is what an index holds of a file to go on from: the parser's state,
// the offset it reads on from, and the Past of the bytes before it.
type Held struct {
	State  []byte
	Offset int64
	Past   Past
}
