package cmd

import (
	"context"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/birdtable/skein/internal/app/usage"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// EngineUsage is the reader of a fleet's tokens from skein-engine's rows;
// cmd/skein wires engineclient's.
var EngineUsage func(state string) spec.EngineUsage //nolint:gochecknoglobals // the binary's wiring, as EngineReads

// UsageOptions are skein usage's flags.
type UsageOptions struct {
	File string
	JSON bool
}

// Usage prints each agent's tokens over the day and the week against its
// ceiling, then the week's tokens by kind and the cache's share of input.
// Tokens the engine's rows could not give are unread, never 0, and said.
func Usage(ctx context.Context, d paths.Dirs, o UsageOptions) int {
	t, code := loadTree(d, o.File) //nolint:contextcheck // the registry bounds its own wait on the Engine
	if t == nil || budgetsRefused(usage.BudgetFindings(t), &code) {
		return code
	}
	if code := wakeForPart(ctx, d, "to read usage", o.JSON); code != 0 {
		return code
	}
	a := usage.Ask{Tree: t, Now: time.Now()}
	if EngineUsage != nil {
		a.Engine = EngineUsage(d.State)
	}
	r := usage.Usage(ctx, a)
	if o.JSON {
		return printJSON(r)
	}
	if err := UsageText(configOut(), r); err != nil {
		return ending.As(ending.Failed, ui.Die("could not print usage: %v", err))
	}
	if r.Unread != "" {
		ui.Warn("tokens unread: %s", r.Unread)
	}
	return 0
}

// UsageText is r as a person reads it: a line an agent, then the week's
// kinds and cache, each in columns.
func UsageText(w io.Writer, r usage.Report) error {
	var b strings.Builder
	fmt.Fprintf(&b, "%s: tokens over the last %s and %s, cache reads left out\n", r.Project, r.Day, r.Week)
	b.WriteString("agent\tkind\taccount\tday\tweek\tceiling\tverdict\n")
	for _, row := range r.Rows {
		fmt.Fprintf(&b, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", row.Agent, dash(row.Kind), dash(row.Account),
			tokens(row.Day), tokens(row.Week), row.Ceiling, row.Verdict)
	}
	kindLines(&b, r)
	cacheLines(&b, r)
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	if _, err := io.WriteString(tw, b.String()); err != nil {
		return err
	}
	return tw.Flush()
}

// kindLines are the week's tokens by kind, an unclassed tool named.
func kindLines(b *strings.Builder, r usage.Report) {
	if len(r.Kinds) == 0 {
		return
	}
	fmt.Fprintf(b, "\nby kind, the last %s\nagent\tkind\tactions\tout\tin\n", r.Week)
	for _, k := range r.Kinds {
		kind := k.Kind
		if k.Tool != "" {
			kind += " (" + k.Tool + ")"
		}
		in := fmt.Sprintf("%.0f", k.In)
		if k.InUnread > 0 {
			in += fmt.Sprintf(", %d unread", k.InUnread)
		}
		fmt.Fprintf(b, "%s\t%s\t%d\t%.0f\t%s\n", k.Agent, kind, k.Actions, k.Out, in)
	}
}

// cacheLines are the week's cache share by model, and whether a call was
// answered by another model than it asked for.
func cacheLines(b *strings.Builder, r usage.Report) {
	if len(r.Cache) == 0 {
		return
	}
	fmt.Fprintf(b, "\ncache, the last %s\nagent\tmodel\tcalls\tcache share\tanother model\n", r.Week)
	for _, c := range r.Cache {
		share := string(reasons.Unread)
		if c.Efficiency != nil {
			share = fmt.Sprintf("%.0f%%", *c.Efficiency*100)
		}
		if c.UnreadCalls > 0 {
			share += fmt.Sprintf(", %d unread", c.UnreadCalls)
		}
		swap := "not recorded"
		if c.ModelDiffers != nil {
			swap = map[bool]string{true: "yes", false: "no"}[*c.ModelDiffers]
		}
		fmt.Fprintf(b, "%s\t%s\t%d\t%s\t%s\n", c.Agent, dash(c.Model), c.Calls, share, swap)
	}
}

// tokens is a window's tokens as a person reads them: unread where the
// engine's rows were not read, and the calls left unread beside the count.
func tokens(t *usage.Tokens) string {
	if t == nil {
		return "unread"
	}
	s := fmt.Sprint(t.Tokens)
	if t.UnreadCalls > 0 {
		s += fmt.Sprintf(" (%d unread)", t.UnreadCalls)
	}
	return s
}

// dash is s, or - where it is empty.
func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
