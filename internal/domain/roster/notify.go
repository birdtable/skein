package formation

// [notify]: who in the fleet is told what, by which channel and when. The
// routes are read here and checked; the one place that decides from them
// that a person is told once is the notice package. With no route nothing
// is sent by route.

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/nearest"
)

// Notify is [notify]: Digest, how long an info notice is held so that the
// ones in that span go as one digest ("" or never for none); Quiet, a span
// of the day, local time, as "22:00-07:00", inside which a notice whose
// kind is not Urgent is held until the span ends; Urgent, the notice kinds
// sent at once inside it (unset for DefaultUrgent); Operator, "none" where
// the project tells no person (OperatorNone), unset otherwise; and the
// routes and channels below.
type Notify struct {
	Operator string                   `toml:"operator"`
	Digest   string                   `toml:"digest"`
	Quiet    string                   `toml:"quiet"`
	Urgent   []string                 `toml:"urgent"`
	Routes   []NotifyRoute            `toml:"route"`
	Channels map[string]NotifyChannel `toml:"channel"`
}

// A NotifyRoute is one [[notify.route]]: the notice kinds it carries, who
// it tells, through which channels, and how long an ask may stay open
// before the next route for its kind is its next step ("" for never). The
// routes for a kind are its steps, in the file's order.
type NotifyRoute struct {
	Kinds    []string `toml:"kinds"`
	To       string   `toml:"to"`
	Channels []string `toml:"channels"`
	Escalate string   `toml:"escalate"`
}

// A NotifyChannel is [notify.channel.<name>]: Content, how much of a
// notice the channel carries, as a content class names it (full,
// redacted, hash or pointer; "" for full). The notice package reads it as
// a class, and refuses one that is not.
type NotifyChannel struct {
	Content string `toml:"content"`
}

// The notice kinds: info tells, an ask waits on a person, an approval waits
// on a person's yes. Only info is ever held for a digest.
const (
	NoticeInfo     = "info"
	NoticeAsk      = "ask"
	NoticeApproval = "approval"
)

// NoticeKinds are the three, as a route's kinds and urgent name them.
func NoticeKinds() []string { return []string{NoticeInfo, NoticeAsk, NoticeApproval} }

// The channels a route may name: an agent's inbox, and the operator's
// push channel, the address machine.toml holds for it.
const (
	ChannelInbox = "inbox"
	ChannelPush  = "push"
)

// NotifyChannels are the channels skein can send through.
func NotifyChannels() []string { return []string{ChannelInbox, ChannelPush} }

// Who a route may tell besides an agent of the roster: the operator, and
// the lead of the agent the notice is about.
const (
	ToOperator = "operator"
	ToLead     = "lead"
)

// OperatorNone is [notify] operator's one value: the project tells no
// person, and its notices go to agents alone. A missing operator channel or
// route is then no failure, and a route to the operator has no one to tell.
const OperatorNone = "none"

// TellsNoPerson is whether [notify] operator is "none".
func (n *Notify) TellsNoPerson() bool { return n != nil && n.Operator == OperatorNone }

// DefaultUrgent are the kinds sent inside the quiet span when urgent is
// unset: a person is waited on.
func DefaultUrgent() []string { return []string{NoticeAsk, NoticeApproval} }

// UrgentKinds are [notify] urgent, or DefaultUrgent where it is unset;
// urgent = [] holds every kind.
func (n *Notify) UrgentKinds() []string {
	if n == nil || n.Urgent == nil {
		return DefaultUrgent()
	}
	return n.Urgent
}

// ParseQuiet is a quiet span, "HH:MM-HH:MM" local time, as the times of day
// it starts and ends, from midnight; false for "" or a span it can't read.
// A span whose end is before its start runs past midnight.
func ParseQuiet(s string) (from, to time.Duration, ok bool) {
	a, b, cut := strings.Cut(s, "-")
	if !cut {
		return 0, 0, false
	}
	start, err1 := time.Parse("15:04", strings.TrimSpace(a))
	end, err2 := time.Parse("15:04", strings.TrimSpace(b))
	if err1 != nil || err2 != nil || start.Equal(end) {
		return 0, 0, false
	}
	of := func(t time.Time) time.Duration {
		return time.Duration(t.Hour())*time.Hour + time.Duration(t.Minute())*time.Minute
	}
	return of(start), of(end), true
}

// Routed is whether [notify] has a [[notify.route]]; a roster with no
// [notify] has none.
func (n *Notify) Routed() bool { return n != nil && len(n.Routes) > 0 }

// checkNotify is what is wrong with [notify]: a time that is not one, a
// kind or a channel skein does not know, a route that
// tells no one or tells them through a channel that can't reach them, and
// an agent not in the roster.
func (f *Formation) checkNotify(byName map[string]*Agent) []error {
	n := f.Notify
	if n == nil {
		return nil
	}
	var errs []error
	bad := func(key string, format string, a ...any) { errs = append(errs, f.errAt(f.line(key), format, a...)) }
	if why := oneOf("value of operator", n.Operator, []string{OperatorNone}); n.Operator != "" && why != "" {
		bad("notify.operator", "[notify] operator: %s, or unset for a project that tells one", why)
	}
	if err := checkDuration(n.Digest); err != nil {
		bad("notify.digest", "[notify] digest %v", err)
	}
	if _, _, ok := ParseQuiet(n.Quiet); n.Quiet != "" && !ok {
		bad("notify.quiet", "[notify] quiet %q is not a span of the day like 22:00-07:00", n.Quiet)
	}
	for _, k := range n.Urgent {
		if why := oneOf("kind", k, NoticeKinds()); why != "" {
			bad("notify.urgent", "[notify] urgent: %s", why)
		}
	}
	for i, r := range n.Routes {
		errs = append(errs, f.checkRoute(i, r, byName)...)
	}
	for _, name := range slices.Sorted(maps.Keys(n.Channels)) {
		key := "notify.channel." + name
		if why := oneOf("channel", name, NotifyChannels()); why != "" {
			bad(key, "[notify.channel.%s]: %s", name, why)
		}
	}
	return errs
}

// checkRoute is what is wrong with the i'th [[notify.route]].
func (f *Formation) checkRoute(i int, r NotifyRoute, byName map[string]*Agent) []error {
	var errs []error
	at := "notify.route[" + strconv.Itoa(i) + "]"
	bad := func(key string, format string, a ...any) {
		line := f.line(at + "." + key)
		if line == 0 {
			line = f.line(at)
		}
		errs = append(errs, f.errAt(line, "[[notify.route]] %d: "+format, append([]any{i + 1}, a...)...))
	}
	if len(r.Kinds) == 0 {
		bad("kinds", "kinds is not set: name the notice kinds it carries, of %s", strings.Join(NoticeKinds(), ", "))
	}
	for _, k := range r.Kinds {
		if why := oneOf("kind", k, NoticeKinds()); why != "" {
			bad("kinds", "%s", why)
		}
	}
	agent := false
	switch _, known := byName[r.To]; {
	case r.To == "":
		bad("to", "to is not set: operator, lead, or an agent of the roster")
	case r.To == ToOperator && f.Notify.TellsNoPerson():
		bad("to", "operator = \"none\" tells no person, so a route to the operator has no one to tell")
	case r.To == ToOperator:
	case r.To == ToLead || known:
		agent = true
	default:
		names := append([]string{ToOperator, ToLead}, slices.Sorted(maps.Keys(byName))...)
		msg := fmt.Sprintf("to %q is not operator, lead or an agent of the roster", r.To)
		if near := nearest.Name(r.To, names); near != "" {
			msg += ". Did you mean " + near + "?"
		}
		bad("to", "%s", msg)
	}
	if len(r.Channels) == 0 {
		bad("channels", "channels is not set: name one of %s", strings.Join(NotifyChannels(), ", "))
	}
	for _, c := range r.Channels {
		switch why := oneOf("channel", c, NotifyChannels()); {
		case why != "":
			bad("channels", "%s", why)
		case c == ChannelInbox && r.To == ToOperator:
			bad("channels", "inbox is an agent's, and the operator has none: tell the operator through push")
		case c == ChannelPush && agent:
			bad("channels", "push is the operator's channel, and %s is an agent: tell an agent through inbox", r.To)
		}
	}
	if err := checkDuration(r.Escalate); err != nil {
		bad("escalate", "escalate %v", err)
	}
	return errs
}

// oneOf is "" where s is one of known, and otherwise what is wrong, with
// the nearest of them.
func oneOf(what, s string, known []string) string {
	if slices.Contains(known, s) {
		return ""
	}
	msg := fmt.Sprintf("%q is not a %s skein knows: one of %s", s, what, strings.Join(known, ", "))
	if near := nearest.Name(s, known); near != "" {
		msg += ". Did you mean " + near + "?"
	}
	return msg
}
