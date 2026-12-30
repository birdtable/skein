package acceptance

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/standin"
)

// sendFlagRows are send's refusals that need no fleet: a note over inbox.MaxText (1000
// bytes) is refused before any roster is read, a usage error, naming --body-file as the way past
// it; a flag with no agent named is refused by its argument rule, a usage error.
var sendFlagRows = []flagRow{
	{name: "a note of 1001 bytes names --body-file", args: []string{"agent", "send", "builder", strings.Repeat("x", 1001), "--apply"}, flags: []string{"--apply"},
		code: ending.Code(ending.Usage), stderr: []string{"the note is 1001 bytes, and one note holds 1000", "skein agent send builder --body-file <file>. Or",
			"--apply isn't needed: skein acts without it. From v0.7 it's refused."}},
	{name: "a note of 990 characters, 20 of them two bytes, is refused at the 1010 bytes the limit compared",
		args: []string{"agent", "send", "builder", strings.Repeat("x", 970) + strings.Repeat("é", 20), "--apply"}, flags: []string{"--apply"},
		code: ending.Code(ending.Usage), stderr: []string{"the note is 1010 bytes, and one note holds 1000"}},
	{name: "send --held names no agent", args: []string{"agent", "send", "--held", "--dry-run"}, flags: []string{"--held"},
		code: ending.Code(ending.Usage), stderr: []string{"name an agent"}},
}

// send's refusals that need no fleet hold through the binary, in parallel; and send with an
// agent, no text and nothing on stdin ends usage, saying how to give one.
//
// What it costs when this fails: a long brief is cut, or refused with no way past it named.
func TestSendsRefusalsAreRows(t *testing.T) {
	t.Parallel()
	runFlagRows(t, sendFlagRows)
	if r := clitest.RunIn(t, t.TempDir(), nil, "agent", "send", "builder"); r.Code != ending.Code(ending.Usage) || !strings.Contains(r.Stderr, "the note has no text") {
		t.Errorf("send builder with no text: exit %d, want usage:\n%s", r.Code, r.Out())
	}
}

// sendFleet is heldAndDeclared with the fake gh, its one ticket open on milestone v1: the
// builder runs idle in the fake tmux, with no hook to deliver what is posted, so a note sent to
// it stays held, and send does not wait for one (SKEIN_SEND_WAIT=0; wake_test.go and
// internal/cli/cmd's stillheld_test.go hold the wait).
// With parked, the builder is parked first: a sleeper, which a note wakes.
func sendFleet(t *testing.T, parked bool) (string, map[string]string, func(args ...string) clitest.Result) {
	t.Helper()
	dir, env, run := heldAndDeclared(t)
	gh := standin.Place(t, t.TempDir(), "gh")
	issue := filepath.Join(t.TempDir(), "issue.json")
	if err := os.WriteFile(issue, []byte(`{"state":"open","milestone":{"title":"v1"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	env["SKEIN_GH"], env["SKEIN_FAKE_GH_STATE"] = gh, issue
	env["SKEIN_SEND_WAIT"] = "0"
	if parked {
		if r := run("agent", "pause", "builder-1", "--apply"); r.Code != 0 {
			t.Fatalf("park: exit %d:\n%s", r.Code, r.Out())
		}
	}
	return dir, env, run
}

func inboxOf(t *testing.T, env map[string]string) string {
	t.Helper()
	return enginetest.Inbox(t, env, "tidy", "builder-1")
}

// notePosted opens the ending of a send whose note is stored.
const notePosted = "the note is posted"

// postedID is the id send says it posted the note as.
var postedID = regexp.MustCompile(`posted to builder-1's inbox as (send-[0-9a-f]+)`)

func posted(t *testing.T, r clitest.Result) string {
	t.Helper()
	m := postedID.FindStringSubmatch(r.Out())
	if m == nil {
		t.Fatalf("send posted no note: exit %d:\n%s", r.Code, r.Out())
	}
	return m[1]
}

// send's flags as rows, each on a fleet of its own (sendFleet):
//   - text posts a note and wakes the sleeper, which starts with it;
//   - --body-file with a path, and with - for stdin, keeps the body beside the inbox and sends
//     a pointer note to it;
//   - --ticket records the ticket on the note;
//   - --decides keeps the note as the decision of the question it answers, with --opinion's agent;
//   - --held lists every note held, and marks the ones the caller may withdraw: an agent's own,
//     and every sender's for the operator, a person;
//   - --withdraw takes one back by its id;
//   - a newer note about the same ticket from the same sender replaces the held one, and the
//     ledger says so.
//
// What it costs when this fails: a note to a sleeping builder wakes nothing, a long brief is lost,
// or two notes about one ticket are both delivered and the older one is acted on.
func TestSendsFlagsAreRows(t *testing.T) {
	t.Parallel()
	for _, r := range []struct {
		name   string
		parked bool
		row    func(t *testing.T, dir string, env map[string]string, run func(args ...string) clitest.Result)
	}{
		{"text posts a note and wakes the sleeper", true, sendWakes},
		{"--body-file keeps the body and sends a pointer", false, sendBodyFile},
		{"--body-file - reads the body from stdin", false, sendBodyStdin},
		{"--ticket records the ticket", false, sendTicket},
		{"--decides and --opinion record the decision", false, sendDecides},
		{"--held lists every note held", false, sendHeld},
		{"--withdraw takes one back by id", false, sendWithdraw},
		{"a newer note on the ticket replaces the held one", false, sendReplaces},
	} {
		t.Run(r.name, func(t *testing.T) {
			t.Parallel()
			dir, env, run := sendFleet(t, r.parked)
			r.row(t, dir, env, run)
		})
	}
}

func sendWakes(t *testing.T, _ string, env map[string]string, run func(args ...string) clitest.Result) {
	r := run("agent", "send", "builder-1", "the review is yours", "--apply")
	posted(t, r)
	if r.Code != 0 {
		t.Fatalf("exit %d:\n%s", r.Code, r.Out())
	}
	c := calls(t, env)
	each := time.NewTicker(200 * time.Millisecond)
	defer each.Stop()
	for end := time.Now().Add(90 * time.Second); strings.Count(c, "new-session -d -s tidy_builder-1") != 2; c = calls(t, env) { // a round of the fleet's wakes it
		if time.Now().After(end) {
			t.Fatalf("the sleeper was not woken:\n%s\n%s\nthe Engine:\n%s", r.Out(), c, enginetest.Output(env))
		}
		<-each.C
	}
	if !strings.Contains(c[strings.LastIndex(c, "new-session -d -s tidy_builder-1"):], "the review is yours") {
		t.Errorf("the start does not carry the note:\n%s", c)
	}
}

// bodyKept checks that body is kept in a file beside builder-1's inbox and that the note posted
// as id is a pointer to it, not the body.
func bodyKept(t *testing.T, env map[string]string, id, body string) {
	t.Helper()
	notes := filepath.Join(env["XDG_STATE_HOME"], "skein", "tidy", "agents", "builder-1", "notes")
	ents, err := os.ReadDir(notes)
	if err != nil || len(ents) != 1 {
		t.Fatalf("the notes beside the inbox: %v %v", ents, err)
	}
	kept, _ := os.ReadFile(filepath.Join(notes, ents[0].Name())) //nolint:gosec // the test's own state
	if string(kept) != body {
		t.Errorf("the body kept is %d bytes, want the %d sent", len(kept), len(body))
	}
	var line string
	for _, l := range strings.Split(inboxOf(t, env), "\n") {
		if strings.Contains(l, `"id":"`+id+`"`) {
			line = l
		}
	}
	if !strings.Contains(line, ents[0].Name()) || strings.Contains(line, body) {
		t.Errorf("the note %s is not a pointer to %s:\n%s", id, ents[0].Name(), line)
	}
}

// longBody is a brief past the note's limit, its end marked so a cut loses it.
var longBody = "The desktop layout, ticket 156\n" + strings.Repeat("Every panel uses the width. ", 47) + "The end of the brief."

func sendBodyFile(t *testing.T, dir string, env map[string]string, run func(args ...string) clitest.Result) {
	file := filepath.Join(dir, "brief.md")
	if err := os.WriteFile(file, []byte(longBody), 0o600); err != nil {
		t.Fatal(err)
	}
	r := run("agent", "send", "builder-1", "--body-file", file, "--apply")
	if r.Code != 0 {
		t.Fatalf("exit %d:\n%s", r.Code, r.Out())
	}
	bodyKept(t, env, posted(t, r), longBody)
}

func sendBodyStdin(t *testing.T, dir string, env map[string]string, _ func(args ...string) clitest.Result) {
	r := clitest.RunStdin(t, dir, env, longBody, "agent", "send", "builder-1", "--body-file", "-", "--apply")
	if r.Code != 0 {
		t.Fatalf("exit %d:\n%s", r.Code, r.Out())
	}
	bodyKept(t, env, posted(t, r), longBody)
}

func sendTicket(t *testing.T, _ string, env map[string]string, run func(args ...string) clitest.Result) {
	r := run("agent", "send", "builder-1", "take it", "--ticket", "me/tidy#41", "--apply")
	if r.Code != 0 {
		t.Fatalf("exit %d:\n%s", r.Code, r.Out())
	}
	id := posted(t, r)
	if !strings.Contains(inboxOf(t, env), `"id":"`+id+`","at":`) || !regexp.MustCompile(`"id":"`+id+`"[^\n]*"ticket":"me/tidy#41"`).MatchString(inboxOf(t, env)) {
		t.Errorf("the note %s does not record me/tidy#41:\n%s", id, inboxOf(t, env))
	}
}

func sendDecides(t *testing.T, _ string, env map[string]string, run func(args ...string) clitest.Result) {
	t.Helper()
	r := run("agent", "send", "builder-1", "take the second", "--decides", "builder-1|ask|2026-12-08T03:00:00Z", "--opinion", "lead", "--apply")
	if r.Code != 0 {
		t.Fatalf("exit %d:\n%s", r.Code, r.Out())
	}
	posted(t, r)
	led := enginetest.Ledger(t, env, "tidy")
	if !strings.Contains(led, `"reason":"answered builder-1|ask|2026-12-08T03:00:00Z"`) {
		t.Errorf("the ledger keeps no decision for the question the note answers:\n%s", led)
	}
}

func sendHeld(t *testing.T, dir string, env map[string]string, run func(args ...string) clitest.Result) {
	t.Helper()
	a := posted(t, run("agent", "send", "builder-1", "the first", "--apply"))
	b := posted(t, run("agent", "send", "builder-1", "the second", "--apply"))
	enginetest.Hold(t, env, "tidy", "builder-1", spec.HeldNote{ID: "send-1ead0001",
		At: time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC), From: "lead", Text: "the lead's"})
	// the operator, a person, may withdraw any sender's
	r := run("agent", "send", "builder-1", "--held", "--dry-run")
	if r.Code != 0 || !strings.Contains(r.Out(), a) || !strings.Contains(r.Out(), b) || !strings.Contains(r.Out(), "send-1ead0001") ||
		!strings.Contains(r.Out(), "3 notes held for builder-1, 3 of which operator may withdraw") {
		t.Errorf("the operator's --held: exit %d, want %s, %s and the lead's:\n%s", r.Code, a, b, r.Out())
	}
	// an agent reads every sender's too, its own marked
	asLead := map[string]string{"SKEIN_AGENT": "lead"}
	for k, v := range env {
		asLead[k] = v
	}
	asLead["SKEIN_AGENT"] = "lead"
	l := clitest.RunIn(t, dir, asLead, "agent", "send", "builder-1", "--held", "--dry-run")
	if l.Code != 0 || !strings.Contains(l.Out(), a) || !strings.Contains(l.Out(), b) || strings.Count(l.Out(), "yours to --withdraw") != 1 ||
		!strings.Contains(l.Out(), "3 notes held for builder-1, 1 of which lead may withdraw") {
		t.Errorf("the lead's --held: exit %d, want all three, its own marked:\n%s", l.Code, l.Out())
	}
}

func sendWithdraw(t *testing.T, _ string, _ map[string]string, run func(args ...string) clitest.Result) {
	id := posted(t, run("agent", "send", "builder-1", "take it back", "--apply"))
	if r := run("agent", "send", "builder-1", "--withdraw", id, "--apply"); r.Code != 0 {
		t.Fatalf("--withdraw: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("agent", "send", "builder-1", "--held", "--dry-run"); strings.Contains(r.Out(), id) {
		t.Errorf("%s is still held after its withdrawal:\n%s", id, r.Out())
	}
}

func sendReplaces(t *testing.T, _ string, env map[string]string, run func(args ...string) clitest.Result) {
	first := run("agent", "send", "builder-1", "the first word on 41", "--ticket", "me/tidy#41", "--apply")
	old := posted(t, first)
	if strings.Contains(first.Out(), "has not delivered") {
		t.Errorf("send waited for a hook this fleet never runs, seconds a row (SKEIN_SEND_WAIT):\n%s", first.Out())
	}
	r := run("agent", "send", "builder-1", "the last word on 41", "--ticket", "me/tidy#41", "--apply")
	newer := posted(t, r)
	if !strings.Contains(r.Out(), "withdrew the note "+old+" held for builder-1: replaced by "+newer+", a newer note from operator on me/tidy#41") {
		t.Errorf("the second send does not say it replaced %s:\n%s", old, r.Out())
	}
	held := run("agent", "send", "builder-1", "--held", "--dry-run").Out()
	if strings.Contains(held, old) || !strings.Contains(held, newer) {
		t.Errorf("held after the replace, want %s alone:\n%s", newer, held)
	}
	led := enginetest.Ledger(t, env, "tidy")
	if !strings.Contains(led, `"action":"dropped"`) || !strings.Contains(led, "the note "+old+" from operator was dropped unread: replaced by "+newer) {
		t.Errorf("the ledger does not say %s was replaced:\n%s", old, led)
	}
}
