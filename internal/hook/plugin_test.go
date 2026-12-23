package hook

import (
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/birdtable/skein/internal/domain/brief"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/retired"
)

// The plugin's spec, what the runtime's adapter writes the plugin from
// (#947): every event the hook answers, each entry's budget the one Run's
// deadline is cut from, SessionStart's wake and Stop's wait as the entries
// that wake an idle session, beside FileChanged's own, the gate and the ask
// guard as the closed entries, on their tools, and every skill under the
// name its frontmatter gives, so Claude loads it by that name.
//
// What it costs when this fails: a guard that can't run lets every push or
// question through, a wake word the hook does not dispatch wakes nobody, or
// a skill is written under a name Claude never loads.
func TestThePluginsSpec(t *testing.T) {
	t.Parallel()
	s := Plugin("/usr/local/bin/skein")
	if s.Program != "/usr/local/bin/skein" || !slices.Equal(s.Events, Events) || s.Contract < 1 {
		t.Errorf("spec %+v", s)
	}
	for ev, word := range map[string]string{EvSessionStart: WakeAtBind, EvStop: WaitAtStop, EvFileChanged: ""} {
		if got, ok := s.Rewake[ev]; !ok || got != word || s.Budget(ev, word) != budgetOf(ev, word) {
			t.Errorf("%s wakes by %q (%v), budget %d", ev, got, ok, s.Budget(ev, word))
		}
	}
	if len(s.Rewake) != 3 || len(s.Closed) != 2 || s.Closed[GuardGate] == "" || !slices.Contains([]string{"Bash", "AskUserQuestion"}, s.Closed[GuardAsk]) {
		t.Errorf("rewake %v, closed %v", s.Rewake, s.Closed)
	}
	if s.Budget(EvPreToolUse, GuardGate) <= s.Budget(EvPreToolUse, "") {
		t.Errorf("a closed guard's budget %d is no more than a recording entry's", s.Budget(EvPreToolUse, GuardGate))
	}
	if len(s.Skills) != 6 {
		t.Errorf("%d skills", len(s.Skills))
	}
	for name, text := range s.Skills {
		head, _, ok := strings.Cut(strings.TrimPrefix(text, "---\n"), "\n---\n")
		if !strings.HasPrefix(text, "---\n") || !ok || !strings.Contains(head, "name: "+name+"\n") || !strings.Contains(head, "description: ") {
			t.Errorf("the %s skill has no frontmatter naming it:\n%s", name, text)
		}
	}
}

// The standdown skill names no command Claude asks a person about under
// acceptEdits: no brace (git log @{u}.. stopped every stand-down of the
// live trial at a permission prompt) and no cd before git. Its
// prose is read as well as its code spans: a builder copies a
// command from a sentence as readily as from a span, and haiku builders
// wrote git log @{u}..HEAD inside "...; echo ---; ..." at most stand-downs,
// which Claude's brace check asks a person about whatever the allow rules
// say. So nowhere in the text is @{ outside a shell quote, and nowhere is
// a ; && || or | that would join a git command to another.
//
// What it costs when this fails: an unattended stand-down stops at a
// permission prompt with nobody there, and the session is never closed.
func TestTheStandDownSkillAsksNoPermission(t *testing.T) {
	for _, cmd := range quoted(StandDownSkill) {
		if strings.Contains(cmd, "cd ") {
			t.Errorf("the skill names %q, which holds a cd", cmd)
		}
	}
	for n, line := range strings.Split(StandDownSkill, "\n") {
		for _, bad := range []string{";", "&&", "||", "|"} {
			if strings.Contains(line, bad) {
				t.Errorf("line %d holds %q, which joins a command to another: %s", n+1, bad, line)
			}
		}
		for i := strings.Index(line, "@{"); i >= 0; i = next(line, i) {
			if i == 0 || (line[i-1] != '\'' && line[i-1] != '"') {
				t.Errorf("line %d holds @{ outside a shell quote: %s", n+1, line)
			}
		}
	}
	if !strings.Contains(StandDownSkill, "`git status -sb`") {
		t.Error("the skill does not say how to see the branch is pushed")
	}
}

// next is the index of the @{ after the one at i in line, or -1.
func next(line string, i int) int {
	j := strings.Index(line[i+2:], "@{")
	if j < 0 {
		return -1
	}
	return i + 2 + j
}

// quoted is every `code span` in s.
func quoted(s string) []string {
	var out []string
	for {
		i := strings.Index(s, "`")
		if i < 0 {
			return out
		}
		s = s[i+1:]
		j := strings.Index(s, "`")
		if j < 0 {
			return out
		}
		out = append(out, s[:j])
		s = s[j+1:]
	}
}

// The plugin carries the team skill, skein:team, with the frontmatter
// Claude loads a skill by, and every command it names is one skein line a
// lead runs as it is: no brace, cd or chain, and --apply where it changes
// something. That a lead's park of another team's agent is refused is
// skein's, held by TestALeadActsOnlyOnTheAgentsUnderIt.
//
// What it costs when this fails: a lead has no way to put away the agents
// it knows are idle, so their seats stay held while new starts queue.
func TestThePluginCarriesTheTeamSkill(t *testing.T) {
	if Plugin("/usr/local/bin/skein").Skills["team"] != TeamSkill {
		t.Fatal("the plugin does not carry the team skill")
	}
	verbs := map[string]bool{}
	for _, cmd := range quoted(TeamSkill) {
		for _, bad := range []string{"@{", "cd ", "&&", ";", "|"} {
			if strings.Contains(cmd, bad) {
				t.Errorf("the skill names %q, which holds %q", cmd, bad)
			}
		}
		f := strings.Fields(cmd)
		if len(f) < 2 || f[0] != "skein" {
			continue
		}
		at := names.Typed(f[1:])
		verbs[at] = true
		if at != names.Status && !strings.HasSuffix(cmd, " --apply") {
			t.Errorf("%q changes something and does not end in --apply", cmd)
		}
	}
	for _, v := range []string{names.Status, names.Park, names.Stop, names.Send, names.Start} {
		if !verbs[v] {
			t.Errorf("the skill does not name skein %s", v)
		}
	}
}

// The dispatch skill ships beside standdown, the same in every project, and
// names a dispatch's steps in order: the issue, skein agent send --apply, the run
// log line. Its commands ask a person about nothing, and it names
// no project.
func TestTheDispatchSkillShipsBesideStandDown(t *testing.T) {
	got := Plugin("/usr/local/bin/skein").Skills["dispatch"]
	if got != DispatchSkill || !strings.HasPrefix(got, "---\nname: dispatch\ndescription: ") {
		t.Fatalf("the plugin does not carry the dispatch skill:\n%s", got)
	}
	last := -1
	for _, step := range []string{"gh issue list", "gh issue create", "skein agent send <agent> <issue url> --apply", "DISPATCH (<your name>)"} {
		i := strings.Index(got, step)
		if i < 0 || i < last {
			t.Errorf("step %q is missing or out of order", step)
			continue
		}
		last = i
	}
	for _, bad := range []string{"@{", "cd ", "&&", ";"} {
		for _, cmd := range quoted(DispatchSkill) {
			if strings.Contains(cmd, bad) {
				t.Errorf("the skill names %q, which holds %q", cmd, bad)
			}
		}
	}
}

// In an agent's shell, gh issue view with --comments prints the comments and never the issue's own
// text, and nothing for an issue with none. So a skill that names that read names the one without
// it too.
//
// What it costs when this fails: an agent works from the comments, or from a title, and never sees
// what the issue asks for.
func TestNoSkillReadsAnIssueByItsCommentsAlone(t *testing.T) {
	t.Parallel()
	seen := false
	for name, skill := range Plugin("/usr/local/bin/skein").Skills {
		cmds := quoted(skill)
		for _, cmd := range cmds {
			body, ok := strings.CutSuffix(cmd, " --comments")
			seen = seen || ok
			if ok && !slices.Contains(cmds, body) {
				t.Errorf("the skill %s names %q and not %q, which prints the issue itself", name, cmd, body)
			}
		}
	}
	if !seen {
		t.Error("no skill names a read of an issue's comments: the check reads nothing")
	}
}

// The pickup skill ships in the plugin, says to take the brief as
// given and to fetch only what it marks unread, and asks a person about
// nothing. A brief with every field present marks nothing unread,
// so the skill sends the agent to no fetch of the card, the phase or the
// log, and the brief names the skill.
func TestPickupSkillTakesTheBriefAsGiven(t *testing.T) {
	if got := Plugin("/usr/local/bin/skein").Skills["pickup"]; got != PickupSkill || !strings.HasPrefix(got, "---\nname: pickup\ndescription: ") {
		t.Fatalf("the plugin does not carry the pickup skill:\n%s", got)
	}
	for _, want := range []string{"Do not read the phase or the run log again", "the card was not", "never overrules them", "marks `unread:`", "git fetch", "`gh issue view <number>` for", "then `gh issue view <number> --comments`"} {
		if !strings.Contains(PickupSkill, want) {
			t.Errorf("the skill does not say %q", want)
		}
	}
	if strings.Contains(PickupSkill, "Do not read your role card") {
		t.Error("the skill tells an agent not to read its role card, which the brief carries only as a summary and a path (#335)")
	}
	for _, bad := range []string{"@{", "cd ", "&&", ";"} {
		for _, cmd := range quoted(PickupSkill) {
			if strings.Contains(cmd, bad) {
				t.Errorf("the skill names %q, which holds %q", cmd, bad)
			}
		}
	}
	whole := brief.Render(brief.Input{Agent: "builder-2", Kind: "builder", Chain: []string{"hub"}, Summary: "tickets", Card: "agents/builder-2.md",
		Phase: "building", PhaseAllows: "starts any", MayAsk: true, Worktree: "/w", Branch: "b", Log: "docs/runs/d.md", LogWhere: "main",
		Now: "NOW (builder-2): #41 at 3f2a9c1", Lead: "hub", MessageMax: 6, MessageWindow: 10 * time.Minute, MessageCeiling: 30})
	if strings.Contains(whole, "unread") || !strings.Contains(whole, "pickup           "+brief.Pickup) {
		t.Errorf("a whole brief marks something unread or does not name the skill:\n%s", whole)
	}
	// The brief carries the card's summary and its path, never the card: a card
	// as long as a rulebook is cut to the cap with its path still in the brief,
	// where the skill sends the agent to read it.
	long := brief.Render(brief.Input{Agent: "builder-2", Kind: "builder", Chain: []string{"hub"}, Summary: strings.Repeat("a rule of the card. ", 900),
		Card: "agents/builder-2.md", MayAsk: true, Lead: "hub"})
	if n := utf8.RuneCountInString(long); n > brief.Max {
		t.Errorf("a brief holding the whole card is %d characters, past the cap of %d", n, brief.Max)
	}
	if !strings.Contains(long, "card             agents/builder-2.md") {
		t.Errorf("a long summary cut the card's path out of the brief:\n%s", long[:min(len(long), 400)])
	}
}

// bypass is the push flag that skips the repo's gate, built so no scan of
// the tree reads it here as written.
const bypass = "no-" + "verify"

// The standdown skill sends a stand-down with a save ref to the push its
// brief names, which the repo's gate lets through, and never names the
// flag that skips the gate.
//
// What it costs when this fails: agents skip the gate to save their work,
// as they did before the save ref, and the gate guards nothing at a
// stand-down.
func TestTheStandDownSkillNamesTheSaveRefAndNoBypass(t *testing.T) {
	t.Parallel()
	for _, want := range []string{"If your brief has a save ref line, run the push it\n   names instead", "the repo's push gate lets that ref through"} {
		if !strings.Contains(StandDownSkill, want) {
			t.Errorf("the skill lacks %q:\n%s", want, StandDownSkill)
		}
	}
	if strings.Contains(strings.ToLower(StandDownSkill), bypass) {
		t.Errorf("the skill names the flag that skips the gate:\n%s", StandDownSkill)
	}
}

// The brief's log line and the stand-down skill's NOW step name `skein log
// now`, and neither tells a seat to run git for its line.
//
// What it costs when this fails: a seat on a stale base, or with no push
// right, commits and pushes its NOW line itself, and a busy run log
// refuses it or takes another seat's line with it.
func TestTheNowLineIsWrittenByTheCommandNeverByGit(t *testing.T) {
	t.Parallel()
	step, _, _ := strings.Cut(StandDownSkill[strings.Index(StandDownSkill, "2. Write your NOW"):], "\n3. ")
	b := brief.Render(brief.Input{Agent: "builder-2", Log: "docs/runs/2026-12-09.md", LogWhere: "acme/hq on its default branch"})
	line := ""
	for l := range strings.SplitSeq(b, "\n") {
		if strings.Contains(l, "docs/runs/2026-12-09.md") {
			line = l
		}
	}
	for what, text := range map[string]string{"the skill's step 2": step, "the brief's log line": line} {
		if !strings.Contains(text, "skein log now") || strings.Contains(text, "git push") || strings.Contains(text, "git commit") {
			t.Errorf("%s does not name the command alone:\n%s", what, text)
		}
	}
}

// What it costs when this fails: a skill tells an agent a command skein now
// refuses, or calls a thing by a word the CLI no longer says.
func TestTheSkillsUseTheCLIsWords(t *testing.T) {
	t.Parallel()
	old := regexp.MustCompile(`(?i)\b(seats?|parks?)\b`)
	for name, text := range Skills() {
		if w := old.FindString(text); w != "" {
			t.Errorf("the %s skill says %q", name, w)
		}
		for _, cmd := range quoted(text) {
			words, ok := strings.CutPrefix(cmd, "skein ")
			if !ok {
				continue
			}
			if r, was := retired.Typed(strings.Fields(words)); was {
				t.Errorf("the %s skill names skein %s, retired for skein %s", name, r.Old, r.New)
			}
		}
	}
}
