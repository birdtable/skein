package report

// The night in numbers, the lines beside the table: each agent's tokens by
// the kind of action that spent them, with the calls' model and effort, from
// the Engine's rows; the databases' sizes at the night's start and end; and
// the runtime's version, as its adapter reports it. Each is nil while it is
// unread, never 0 (R5).

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/dustin/go-humanize"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// KindTokens are the tokens one kind of action spent on one model and
// effort over the span: the Engine's kind_tokens_v, a model or an effort ""
// where the calls recorded none. In sums the shares that were read, and
// InUnread counts those that were not, which add nothing.
type KindTokens struct {
	Kind     string `json:"kind"`
	Tool     string `json:"tool,omitempty"`
	Model    string `json:"model"`
	Effort   string `json:"effort"`
	Actions  int64  `json:"actions"`
	Out      int64  `json:"outTokens"`
	In       int64  `json:"inTokens"`
	InUnread int64  `json:"inUnread"`
}

// SizeAt is one database's size at the night's start and at its end: the
// last size measured at or before each, nil where none was, or where the
// measure could not read it.
type SizeAt struct {
	Database string `json:"database"`
	Start    *int64 `json:"start"`
	End      *int64 `json:"end"`
}

// kindsOf are agent's tokens by kind over the span, as the Engine's rows say
// them, nil when the rows were not read; an agent with no row spent none.
func kindsOf(in Inputs, agent string) []KindTokens {
	if in.SpansErr != "" || in.Spans == nil {
		return nil
	}
	out := []KindTokens{}
	for _, k := range in.Spans[agent].Kinds {
		out = append(out, KindTokens{Kind: k.Kind, Tool: k.Tool, Model: k.Model, Effort: k.Effort, Actions: k.Actions,
			Out: int64(math.Round(k.Out)), In: int64(math.Round(k.In)), InUnread: k.InUnread})
	}
	return out
}

// plusKinds is a and b summed by kind, tool, model and effort, in that
// order: nil when either is unread.
func plusKinds(a, b []KindTokens) []KindTokens {
	if a == nil || b == nil {
		return nil
	}
	type key struct{ kind, tool, model, effort string }
	sum := map[key]*KindTokens{}
	for _, k := range append(slices.Clone(a), b...) {
		at := key{k.Kind, k.Tool, k.Model, k.Effort}
		s, ok := sum[at]
		if !ok {
			s = &KindTokens{Kind: k.Kind, Tool: k.Tool, Model: k.Model, Effort: k.Effort}
			sum[at] = s
		}
		s.Actions, s.Out, s.In, s.InUnread = s.Actions+k.Actions, s.Out+k.Out, s.In+k.In, s.InUnread+k.InUnread
	}
	out := make([]KindTokens, 0, len(sum))
	for _, s := range sum {
		out = append(out, *s)
	}
	slices.SortFunc(out, func(x, y KindTokens) int {
		return cmp.Or(cmp.Compare(x.Kind, y.Kind), cmp.Compare(x.Tool, y.Tool), cmp.Compare(x.Model, y.Model), cmp.Compare(x.Effort, y.Effort))
	})
	return out
}

// sizesAt are each database's sizes at in's start and end, by database,
// nil when the sizes were not read.
func sizesAt(in Inputs) []SizeAt {
	if in.SizesErr != "" || in.Sizes == nil {
		return nil
	}
	by := map[string]*SizeAt{}
	last := map[string][2]spec.DatabaseSize{}
	for _, s := range in.Sizes {
		if _, ok := by[s.Database]; !ok {
			by[s.Database] = &SizeAt{Database: s.Database}
		}
		l := last[s.Database]
		if !s.MeasuredAt.After(in.Since) && s.MeasuredAt.After(l[0].MeasuredAt) {
			l[0] = s
		}
		if !s.MeasuredAt.After(in.Now) && s.MeasuredAt.After(l[1].MeasuredAt) {
			l[1] = s
		}
		last[s.Database] = l
	}
	out := make([]SizeAt, 0, len(by))
	for name, s := range by {
		l := last[name]
		s.Start, s.End = measured(l[0]), measured(l[1])
		out = append(out, *s)
	}
	slices.SortFunc(out, func(x, y SizeAt) int { return cmp.Compare(x.Database, y.Database) })
	return out
}

// measured is s's size, nil for no measure or one that could not read it.
func measured(s spec.DatabaseSize) *int64 {
	if s.MeasuredAt.IsZero() || s.Unread != "" {
		return nil
	}
	return new(s.Bytes)
}

// moreLines are the night's lines beside the table: the tokens by kind,
// each agent's and the fleet's, the databases' sizes and the runtime.
func moreLines(b *strings.Builder, n Numbers) {
	p := func(format string, a ...any) { fmt.Fprintf(b, format, a...) }
	switch {
	case n.Fleet.Kinds == nil:
		p("- tokens by kind: %s\n", unreadWord)
	case len(n.Fleet.Kinds) == 0:
		p("- tokens by kind: none in the span\n")
	default:
		p("\n| agent | kind | model | effort | actions | output | input |\n|---|---|---|---|---|---|---|\n")
		row := func(name string, ks []KindTokens) {
			for _, k := range ks {
				p("| %s | %s | %s | %s | %d | %d | %s |\n", name, kindWords(k), orUnread(k.Model), orUnread(k.Effort), k.Actions, k.Out, inWords(k))
			}
		}
		for _, a := range n.Agents {
			row(a.Agent, a.Kinds)
		}
		row("fleet", n.Fleet.Kinds)
		p("\n")
	}
	switch {
	case n.Sizes == nil:
		p("- databases at the night's start and end: %s\n", unreadWord)
	case len(n.Sizes) == 0:
		p("- databases at the night's start and end: none measured\n")
	}
	for _, s := range n.Sizes {
		p("- %s: %s at the night's start, %s at its end\n", s.Database, sizeWords(s.Start), sizeWords(s.End))
	}
	p("- runtime version: %s\n", orUnread(deref(n.Runtime)))
}

// kindWords is k's kind, with the tool it names where it is unclassed.
func kindWords(k KindTokens) string {
	if k.Tool == "" {
		return k.Kind
	}
	return k.Kind + " (" + k.Tool + ")"
}

// inWords is k's input, and how many of its shares were unread.
func inWords(k KindTokens) string {
	if k.InUnread == 0 {
		return strconv.FormatInt(k.In, 10)
	}
	return fmt.Sprintf("%d, %d unread", k.In, k.InUnread)
}

// sizeWords is n bytes in words, unreadWord for nil.
func sizeWords(n *int64) string {
	if n == nil {
		return unreadWord
	}
	return humanize.IBytes(uint64(max(*n, 0)))
}

// orUnread is s, or unreadWord where it is "".
func orUnread(s string) string { return cmp.Or(s, unreadWord) }

// deref is *s, "" for nil.
func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
