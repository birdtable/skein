package rostertree

import (
	"slices"
	"strings"
	"testing"
	"time"

	domainroster "github.com/birdtable/skein/internal/domain/roster"
)

// A whole [notify] reads: the digest, the quiet span, urgent, the routes in
// the file's order and each channel's content.
//
// What it costs when this fails: a route a person wrote tells no one, or
// the wrong person, or at the wrong time.
func TestNotifyReads(t *testing.T) {
	t.Parallel()
	src := base + builder + `
[notify]
digest = "30m"
quiet  = "22:00-07:00"
urgent = ["ask"]

[[notify.route]]
kinds    = ["ask", "approval"]
to       = "operator"
channels = ["push"]
escalate = "20m"

[[notify.route]]
kinds    = ["info"]
to       = "builder"
channels = ["inbox"]

[notify.channel.push]
content = "pointer"
`
	f, err := ParseRoster("skein.toml", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	n := f.Notify
	if n == nil || n.Digest != "30m" || n.Quiet != "22:00-07:00" || !slices.Equal(n.UrgentKinds(), []string{"ask"}) {
		t.Fatalf("[notify]: %+v", n)
	}
	if len(n.Routes) != 2 || n.Routes[0].To != domainroster.ToOperator || n.Routes[0].Escalate != "20m" || n.Routes[1].To != "builder" || !slices.Equal(n.Routes[1].Channels, []string{domainroster.ChannelInbox}) {
		t.Errorf("routes: %+v", n.Routes)
	}
	if n.Channels[domainroster.ChannelPush].Content != "pointer" {
		t.Errorf("channels: %+v", n.Channels)
	}
	if u := (*domainroster.Notify)(nil).UrgentKinds(); !slices.Equal(u, domainroster.DefaultUrgent()) {
		t.Errorf("no [notify]: urgent %v", u)
	}
	if u := (&domainroster.Notify{Urgent: []string{}}).UrgentKinds(); len(u) != 0 {
		t.Errorf("urgent = []: %v", u)
	}
	if f, err := ParseRoster("skein.toml", []byte(base+builder)); err != nil || f.Notify != nil {
		t.Errorf("no [notify]: %+v, %v", f, err)
	}
}

// Each mistake in [notify] is refused with its line and what is wrong, a
// misspelt word with the nearest one.
//
// What it costs when this fails: a typo in a route reads as no route, and
// the person it was meant to reach is never told.
func TestNotifyMistakesAreRefusedByLine(t *testing.T) {
	t.Parallel()
	route := func(body string) string { return base + builder + "\n[[notify.route]]\n" + body }
	for name, c := range map[string]struct{ src, want string }{
		"digest":        {base + builder + "\n[notify]\ndigest = \"soon\"\n", `skein.toml:13: [notify] digest "soon" is not a time`},
		"quiet":         {base + builder + "\n[notify]\nquiet = \"22-7\"\n", `skein.toml:13: [notify] quiet "22-7" is not a span of the day like 22:00-07:00`},
		"urgent":        {base + builder + "\n[notify]\nurgent = [\"aks\"]\n", `skein.toml:13: [notify] urgent: "aks" is not a kind skein knows: one of info, ask, approval. Did you mean ask?`},
		"no kinds":      {route("to = \"operator\"\nchannels = [\"push\"]\n"), `[[notify.route]] 1: kinds is not set`},
		"kind":          {route("kinds = [\"infos\"]\nto = \"operator\"\nchannels = [\"push\"]\n"), `skein.toml:13: [[notify.route]] 1: "infos" is not a kind skein knows: one of info, ask, approval. Did you mean info?`},
		"no to":         {route("kinds = [\"ask\"]\nchannels = [\"push\"]\n"), `[[notify.route]] 1: to is not set`},
		"to":            {route("kinds = [\"ask\"]\nto = \"buidler\"\nchannels = [\"inbox\"]\n"), `skein.toml:14: [[notify.route]] 1: to "buidler" is not operator, lead or an agent of the roster. Did you mean builder?`},
		"no channels":   {route("kinds = [\"ask\"]\nto = \"operator\"\n"), `[[notify.route]] 1: channels is not set`},
		"channel":       {route("kinds = [\"ask\"]\nto = \"operator\"\nchannels = [\"pushh\"]\n"), `skein.toml:15: [[notify.route]] 1: "pushh" is not a channel skein knows: one of inbox, push. Did you mean push?`},
		"operator file": {route("kinds = [\"ask\"]\nto = \"operator\"\nchannels = [\"inbox\"]\n"), `[[notify.route]] 1: inbox is an agent's, and the operator has none`},
		"agent push":    {route("kinds = [\"ask\"]\nto = \"lead\"\nchannels = [\"push\"]\n"), `[[notify.route]] 1: push is the operator's channel, and lead is an agent`},
		"escalate":      {route("kinds = [\"ask\"]\nto = \"operator\"\nchannels = [\"push\"]\nescalate = \"later\"\n"), `skein.toml:16: [[notify.route]] 1: escalate "later" is not a time`},
		"channel name":  {base + builder + "\n[notify.channel.slack]\ncontent = \"full\"\n", `[notify.channel.slack]: "slack" is not a channel skein knows: one of inbox, push`},
		"operator":      {base + builder + "\n[notify]\noperator = \"nobody\"\n", `skein.toml:13: [notify] operator: "nobody" is not a value of operator skein knows: one of none`},
		"operator near": {base + builder + "\n[notify]\noperator = \"nnoe\"\n", `Did you mean none?`},
		"none route":    {base + builder + "\n[notify]\noperator = \"none\"\n\n[[notify.route]]\nkinds = [\"ask\"]\nto = \"operator\"\nchannels = [\"push\"]\n", `skein.toml:17: [[notify.route]] 1: operator = "none" tells no person, so a route to the operator has no one to tell`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := ParseRoster("skein.toml", []byte(c.src))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("got %v, want %q", err, c.want)
			}
		})
	}
}

// operator = "none" is a project that tells no person: it reads, and a
// route to an agent stands beside it.
//
// What it costs when this fails: a fleet run with no person to tell is
// warned of a missing channel at every plan.
func TestNotifyOperatorNoneTellsNoPerson(t *testing.T) {
	t.Parallel()
	f, err := ParseRoster("skein.toml", []byte(base+builder+"\n[notify]\noperator = \"none\"\n\n[[notify.route]]\nkinds = [\"ask\"]\nto = \"lead\"\nchannels = [\"inbox\"]\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !f.Notify.TellsNoPerson() {
		t.Errorf("operator = \"none\" read as %+v", f.Notify)
	}
	if g, err := ParseRoster("skein.toml", []byte(base+builder)); err != nil || g.Notify.TellsNoPerson() {
		t.Errorf("no [notify] tells no person: %v", err)
	}
}

// An unknown key in [notify] or a route is told with its line and the
// nearest key, as every unknown key is.
//
// What it costs when this fails: escalte = "20m" reads as no escalation.
func TestNotifyUnknownKeyIsToldWithTheNearest(t *testing.T) {
	t.Parallel()
	f, err := ParseRoster("skein.toml", []byte(base+builder+"\n[[notify.route]]\nkinds = [\"ask\"]\nto = \"operator\"\nchannels = [\"push\"]\nescalte = \"20m\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	if u := f.Unknown(); len(u) != 1 || u[0].Line != 16 || !strings.HasSuffix(u[0].Msg, "Did you mean escalate?") {
		t.Errorf("warned %+v", u)
	}
}

// ParseQuiet reads a span of the day, one past midnight among them, and
// refuses what is not one.
func TestParseQuiet(t *testing.T) {
	t.Parallel()
	if from, to, ok := domainroster.ParseQuiet("22:00-07:30"); !ok || from != 22*time.Hour || to != 7*time.Hour+30*time.Minute {
		t.Errorf("22:00-07:30: %v %v %v", from, to, ok)
	}
	if from, to, ok := domainroster.ParseQuiet(" 12:00 - 13:00 "); !ok || from != 12*time.Hour || to != 13*time.Hour {
		t.Errorf("12:00-13:00: %v %v %v", from, to, ok)
	}
	for _, s := range []string{"", "22:00", "22:00-22:00", "25:00-07:00", "10pm-7am"} {
		if _, _, ok := domainroster.ParseQuiet(s); ok {
			t.Errorf("%q read as a span", s)
		}
	}
}
