package report

import (
	"fmt"
	"strings"
	"time"

	"github.com/dustin/go-humanize"
	"github.com/dustin/go-humanize/english"

	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Markdown is the report as a person reads it, in the order the operator
// asked: what needs them first.
func Markdown(r Report) string {
	var b strings.Builder
	p := func(format string, a ...any) { fmt.Fprintf(&b, format, a...) }
	z := zoneOf(r)
	p("# %s, %s to %s\n", r.Project, z.stamp(r.Since), z.stamp(r.Until))
	itemSection(&b, "Decided", r.Decided, z)
	itemSection(&b, "Open questions", r.Open, z)
	p("\n")

	p("## Needs you: %s, about %d minutes\n\n", english.Plural(len(r.NeedsYou), "item", ""), r.ReviewMinutes)
	if len(r.NeedsYou) == 0 {
		p("Nothing.\n")
	}
	for _, n := range r.NeedsYou {
		p("- %s (%d min)\n", n.What, n.Minutes)
	}

	e2eSection(&b, r.E2E)
	sections(&b, r, z)
	return b.String()
}

func e2eSection(b *strings.Builder, e E2E) {
	p := func(format string, a ...any) { fmt.Fprintf(b, format, a...) }
	p("\n## What E2E proved\n\nproven %d, waiting for E2E %d (%d min), failed E2E %d\n\n", len(e.Proven), len(e.Waiting), len(e.Waiting)*Minutes["waiting for E2E"], len(e.Failed))
	for _, g := range []struct {
		name string
		vs   []spec.Verdict
	}{{"proven", e.Proven}, {"failed E2E", e.Failed}, {"waiting for E2E", e.Waiting}} {
		for _, v := range g.vs {
			line := "- " + g.name + " " + v.Subject
			if v.SHA != "" {
				line += " at " + v.SHA
			}
			if v.Note != "" {
				line += ": " + v.Note
			}
			p("%s (%s, %s)\n", line, v.Agent, v.Where)
		}
	}
	if len(e.Proven)+len(e.Waiting)+len(e.Failed) == 0 {
		p("No verdict in the run logs or the messages: the E2E role writes `E2E (<name>): proven|failed|waiting <subject> at <sha> — <note>`.\n")
	}
}

// sections are the rest, after the proof of record.
func sections(b *strings.Builder, r Report, z zone) {
	p := func(format string, a ...any) { fmt.Fprintf(b, format, a...) }

	itemSection(b, "Failures", r.Failures, z)
	itemSection(b, "Stalls", r.Stalls, z)
	stallNoticeSection(b, r.StallNotices)
	toldSection(b, r.Told)
	refusalSection(b, r.Refusals, z)
	blockedSection(b, r.Blocked)
	restartSection(b, r.Restarts, z)
	numberSection(b, r.Numbers)
	judgedSection(b, r, z)
	roleSection(b, r.Roles)
	if len(r.Budgets) > 0 {
		p("\n## Budgets\n\n")
		for _, l := range r.Budgets {
			p("- %s\n", l)
		}
	}
	spanSection(b, r)
	queueSection(b, r.QueueWaits, z)
	if len(r.Disk) > 0 {
		p("\n## Disk\n\n")
		for _, l := range r.Disk {
			p("- %s\n", l)
		}
	}
	if len(r.Unread) > 0 {
		p("\n## Not read\n\n")
		for _, u := range r.Unread {
			p("- %s\n", u)
		}
	}
}

func itemSection(b *strings.Builder, title string, l []Item, z zone) {
	p := func(format string, a ...any) { fmt.Fprintf(b, format, a...) }
	p("\n## %s\n\n", title)
	if len(l) == 0 {
		p("None.\n")
	}
	for _, it := range l {
		at := ""
		if !it.At.IsZero() {
			at = z.clock(it.At) + " "
		}
		p("- %s%s: %s\n", at, it.Agent, it.What)
	}
}

func stallNoticeSection(b *strings.Builder, l []StallNotices) {
	p := func(format string, a ...any) { fmt.Fprintf(b, format, a...) }
	p("\n## Stall notices answered\n\n")
	if len(l) == 0 {
		p("None.\n")
	}
	for _, x := range l {
		line := fmt.Sprintf("- %s: %s, %d answered, %d \"not blocked\"", x.Lead, english.Plural(x.Notices, "notice", ""), x.Answered, x.NotBlocked)
		if x.Unread > 0 {
			line += fmt.Sprintf(", %d reply unread", x.Unread)
		}
		p("%s\n", line)
	}
}

func refusalSection(b *strings.Builder, refusals []Refusal, z zone) {
	p := func(format string, a ...any) { fmt.Fprintf(b, format, a...) }
	p("\n## Guard refusals\n\n")
	if len(refusals) == 0 {
		p("None.\n")
	}
	for _, x := range refusals {
		p("- %s, %s: %s, last at %s: %s\n", x.Guard, x.Agent, english.Plural(x.Count, "refusal", ""), z.clock(x.Last), x.Reason)
	}
}

func restartSection(b *strings.Builder, restarts []Restart, z zone) {
	p := func(format string, a ...any) { fmt.Fprintf(b, format, a...) }
	p("\n## Restarts\n\n")
	if len(restarts) == 0 {
		p("None.\n")
	}
	for _, x := range restarts {
		change := "config " + hash(x.From) + " → " + hash(x.To)
		if x.From == x.To {
			change = "same config " + hash(x.To)
		}
		if len(x.Fields) > 0 {
			change += " (" + strings.Join(x.Fields, ", ") + ")"
		}
		at := ""
		if !x.At.IsZero() {
			at = z.clock(x.At) + " "
		}
		p("- %s%s, %s: %s\n", at, x.Agent, x.Source, change)
	}
}

func roleSection(b *strings.Builder, roles []Role) {
	p := func(format string, a ...any) { fmt.Fprintf(b, format, a...) }
	p("\n## Tokens and RAM per role\n\n| role | agents | input | output | cache read | cache write | RAM peak |\n|---|---|---|---|---|---|---|\n")
	for _, x := range roles {
		ram := "unread"
		if x.RAMPeak != nil {
			ram = humanize.IBytes(uint64(max(*x.RAMPeak, 0)))
		}
		tok := func(n int64) string { return roster.Thousands(int(n)) }
		agents := strings.Join(x.Agents, ", ")
		if len(x.TokensUnread) > 0 {
			agents += " (tokens unread: " + strings.Join(x.TokensUnread, ", ") + ")"
		}
		if x.CallsUnread > 0 {
			agents += " (" + english.Plural(int(x.CallsUnread), "call", "") + " unread)"
		}
		p("| %s | %s | %s | %s | %s | %s | %s |\n", x.Role, agents, tok(x.Tokens.Input), tok(x.Tokens.Output), tok(x.Tokens.CacheRead), tok(x.Tokens.CacheWrite), ram)
	}
}

func queueSection(b *strings.Builder, waits []Wait, z zone) {
	p := func(format string, a ...any) { fmt.Fprintf(b, format, a...) }
	p("\n## Queue waits\n\n")
	if len(waits) == 0 {
		p("None.\n")
	}
	for _, w := range waits {
		how := "still queued"
		if w.Admitted != nil {
			how = "started after " + minutes(w.Admitted.Sub(w.Held))
		}
		why := ""
		if w.Why != "" {
			why = ": " + w.Why
		}
		p("- %s queued at %s, %s%s\n", w.Agent, z.clock(w.Held), how, why)
	}
}

// A zone is how the report prints a time: in the zone the report was made in
// (its end's), the offset shown. The header always carries it. A time in a
// section carries it only when the span crosses a change of offset, a
// summer-time change, where 02:30 happens twice and only the offset tells
// the two apart.
type zone struct {
	loc  *time.Location
	each bool
}

func zoneOf(r Report) zone {
	loc := r.Until.Location()
	_, from := r.Since.In(loc).Zone()
	_, to := r.Until.In(loc).Zone()
	return zone{loc: loc, each: from != to}
}

func (z zone) stamp(t time.Time) string { return t.In(z.loc).Format("2 Jan 15:04 -07:00") }

func (z zone) clock(t time.Time) string {
	if z.each {
		return t.In(z.loc).Format("15:04 -07:00")
	}
	return t.In(z.loc).Format("15:04")
}

func hash(h string) string {
	if h == "" {
		return "unread"
	}
	if len(h) > 7 {
		return h[:7]
	}
	return h
}

func minutes(d time.Duration) string {
	m := int(d.Round(time.Minute) / time.Minute)
	if m < 60 {
		return fmt.Sprintf("%dm", m)
	}
	return fmt.Sprintf("%dh%02dm", m/60, m%60)
}
