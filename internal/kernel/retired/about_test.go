package retired

import (
	"slices"
	"strings"
	"testing"
)

// typedAs is each renamed command typed with args behind it, or in its name's
// place, by the lines that do the same in 0.6. An agent's line is no fleet's,
// and a noun alone takes no name, and one flag at most. A flag the table has is
// a row of its own. A second word behind a team is its lead, which the new form
// puts behind a flag; two words that are a 0.6 command are no team and its lead.
func typedAs(args []string) map[string][]string {
	out := map[string][]string{}
	if slices.ContainsFunc(args, func(a string) bool {
		return slices.ContainsFunc(rows, func(r Name) bool { return formOf(r.Old).flag == a })
	}) {
		return out
	}
	bare := len(args) == 0 || strings.HasPrefix(args[0], "-")
	for _, r := range rows {
		if r.Kind != Command && r.Kind != Flag || r.New == "" || strings.HasPrefix(r.Old, "-") {
			continue
		}
		old, rest := formOf(r.Old), args
		if old.named {
			if bare {
				continue
			}
			rest = args[1:]
		}
		lead := len(rest) > 0 && !strings.HasPrefix(rest[0], "-")
		say := func(form string) string {
			if old.named {
				form = strings.NewReplacer("<name>", args[0], "<team>", args[0]).Replace(form)
			}
			return strings.TrimSpace("skein " + form + " " + strings.Join(rest, " "))
		}
		for _, now := range []string{r.New, r.Also} {
			if old.words[0] == "team" && len(rest) > 0 && lead != (now == r.New) {
				continue // a lead has its flag, and a flag alone none
			}
			if old.words[0] == "team" && slices.Contains(current(), strings.Join(args, " ")) {
				continue
			}
			if now == "" || isNoun(now) && len(args) > 1 || !bare && (isNoun(now) || now == r.Also && strings.HasPrefix(now, fleetNoun)) {
				continue
			}
			line, to := say(r.Old), say(now)
			if old.words[0] == "lead" { // the lead's name moves behind the flag
				if len(rest) == 0 {
					continue
				}
				line, to = "skein lead "+args[0]+" --team "+strings.Join(rest, " "), "skein team update "+strings.Join(rest, " ")+" --lead "+args[0]
			}
			out[line] = append(out[line], to)
		}
	}
	return out
}

// loses is each line rule held under an old name that neither it nor what
// Denied says of it holds under the new one, with no argument, one and two, typed
// alone and behind another command: the rule's own words are among them, as what
// it is likeliest to hold.
func loses(rule string) (lost []string, held int) {
	_, body, ok := ruleBody(rule)
	if !ok {
		return nil, 0
	}
	words := []string{"web", "--json"}
	for _, w := range strings.FieldsFunc(body, func(r rune) bool { return r == '*' || r == ' ' }) {
		if w != "skein" && !strings.ContainsAny(w, separators) && !slices.Contains(words, w) && len(words) < 8 {
			words = append(words, w)
		}
	}
	args := [][]string{nil}
	for _, a := range words {
		args = append(args, []string{a})
		for _, b := range words {
			args = append(args, []string{a, b})
		}
	}
	as := []string{"Bash(" + body + ")"}
	now := slices.Clone(as)
	for _, d := range Denied(rule) {
		_, body, _ := ruleBody(d)
		now = append(now, "Bash("+body+")")
	}
	behind := []string{"", "cd shop; "}
	if i := strings.LastIndexAny(body, separators); i >= 0 {
		behind = append(behind, strings.ReplaceAll(body[:i+1], star, "x")+" ")
	}
	for _, a := range args {
		for old, news := range typedAs(a) {
			for _, first := range behind {
				if !matched(as, first+old) {
					continue
				}
				held++
				for _, line := range news {
					if !matched(now, first+line) {
						lost = append(lost, first+old+" => "+first+line)
					}
				}
			}
		}
	}
	slices.Sort(lost)
	return slices.Compact(lost), held
}

// aboutOthers are denies on other programs, open on a * that can stand for
// skein and an old command whole, as rosters write them.
var aboutOthers = []string{ //nolint:gochecknoglobals // read only
	"Bash(*python3 *)", "Bash(*sed * -i*)", "Bash(*go vet *)", "Bash(*git * --no-verify*)", "Bash(*git*config*alias*)",
	"Bash(*.env)", "Bash(*; prune *)", "Bash(* | sh*)", "Bash(*gh auth status * -t*)", "Bash(*rm -rf *)",
	"Bash(*go test*)", "Bash(git push * main)",
}

// behindOthers are denies that hold an old command behind another one.
var behindOthers = []string{ //nolint:gochecknoglobals // read only
	"Bash(*;* down *)", "Bash(*; down*)", "Bash(cd *; * status*)", "Bash(*&&* park *)", "Bash(* | * --project prod*)",
	"Bash(skein ps; * down*)", "Bash(*;*skein up*)", "Bash(cd shop; * lead * --team*)",
}

// A deny on another program gains no new names, a team's lead aside: a line it
// held under an old name of skein's it holds under the new one as it is written. One that says an
// old command, flag or variable gains the new name, whatever its * stands for.
//
// What it costs when this fails: every such deny is written eight times over
// and an agent's settings outgrow what its runtime reads, or a command a rule
// stopped runs under its new name.
func TestADenyOnAnotherProgramGainsNoNewName(t *testing.T) {
	t.Parallel()
	for _, rule := range aboutOthers {
		for _, now := range Denied(rule) {
			if !strings.Contains(now, " team update") { // whose rename moves a name past the text around it
				t.Errorf("%s gained %s", rule, now)
			}
		}
	}
	for rule, line := range map[string]string{
		"Bash(* down*)":           "skein fleet stop",
		"Bash(*;* down *)":        "cd shop; skein fleet stop web",
		"Bash(cd *; * down*)":     "cd shop; skein --quiet fleet stop",
		"Bash(skein ps; * down*)": "skein ps; skein fleet stop",
		"Bash(*go test*)":         "skein team update go --lead test",
		"Bash(* go test*)":        "skein team update go --lead test --json",
		"Bash(*--all*)":           "skein fleet stop",
		"Bash(*python3 *)":        "skein team update core --lead python3",
		"Bash(* release *)":       "skein agent send --held web",
		"Bash(*--quiet down*)":    "skein --quiet fleet stop",
		"Bash(*--project *)":      "skein agent stop --fleet acme",
		"Bash(* --project prod*)": "skein agent stop --fleet prod",
		"Bash(*SKEIN_PROJECT=*)":  "SKEIN_FLEET=acme make",
	} {
		if held := append([]string{rule}, Denied(rule)...); !matched(held, line) {
			t.Errorf("%s: %q runs, of %q", rule, line, held)
		}
	}
}

// A line a rule held under an old name is held under the new one, whatever
// program the rule is about.
//
// What it costs when this fails: a command a person's rule stopped runs from
// the day of the upgrade, and nobody is told.
func TestALineHeldUnderAnOldNameIsHeldUnderTheNew(t *testing.T) {
	t.Parallel()
	n := 0
	for _, rule := range slices.Concat(madeUp(t), aboutOthers, behindOthers) {
		lost, held := loses(rule)
		n += held
		if len(lost) > 0 {
			t.Errorf("%s: %d lines run now, the first %q", rule, len(lost), lost[:min(4, len(lost))])
		}
	}
	if n < 4000 {
		t.Errorf("%d old lines held: too few to say anything", n)
	}
}

// A line a gate's own pattern held under an old name is held under the new one.
//
// What it costs when this fails: a command the gate asks about runs unasked
// from the day of the upgrade.
func TestALineAGatePatternHeldIsHeldUnderTheNew(t *testing.T) {
	t.Parallel()
	n := 0
	for _, pattern := range []string{
		"* go test *", "* go test", "* go tes?", "* down *", "* python3 *", "* engine stop *", "* team *", "* release *",
		"skein lead *", "skein stop *", "skein * --project prod *", "skein team go test", "git push*",
	} {
		now := append([]string{pattern}, DeniedWords(pattern)...)
		for _, args := range [][]string{nil, {"web"}, {"--json"}, {"python3"}, {"go", "test"}, {"web", "python3"}, {"python3", "web"}, {"web", "--json"}, {"web", "down"}, {"engine", "stop"}} {
			for old, news := range typedAs(args) {
				if !gated([]string{pattern}, old) {
					continue
				}
				n++
				for _, line := range news {
					if !gated(now, line) {
						t.Errorf("%s: %q runs, of %q", pattern, line, now)
					}
				}
			}
		}
	}
	if n < 200 {
		t.Errorf("%d old lines held: too few to say anything", n)
	}
}
