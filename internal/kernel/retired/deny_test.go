package retired

import (
	"path"
	"slices"
	"strings"
	"testing"
)

// matched is whether the harness matches line by one of rules: a * is any
// run of characters.
func matched(rules []string, line string) bool {
	return slices.ContainsFunc(rules, func(r string) bool {
		pat := strings.TrimSuffix(strings.TrimPrefix(r, "Bash("), ")")
		at := make([]bool, len(line)+1) // where in line the pattern so far may end
		at[0] = true
		for _, c := range []byte(pat) {
			next := make([]bool, len(line)+1)
			for i := range at {
				if c == '*' {
					next[i] = at[i] || i > 0 && next[i-1]
				} else {
					next[i] = i > 0 && at[i-1] && line[i-1] == c
				}
			}
			at = next
		}
		return at[len(line)]
	})
}

// gated is whether the gate matches line's words by one of patterns, a * on
// its own any number of words and one in a word a part of it.
func gated(patterns []string, line string) bool {
	var match func(p, w []string) bool
	match = func(p, w []string) bool {
		switch {
		case len(p) == 0:
			return len(w) == 0
		case p[0] == "*":
			return match(p[1:], w) || len(w) > 0 && match(p, w[1:])
		case len(w) == 0:
			return false
		}
		ok, err := path.Match(p[0], w[0])
		return err == nil && ok && match(p[1:], w[1:])
	}
	return slices.ContainsFunc(patterns, func(p string) bool { return match(strings.Fields(p), strings.Fields(line)) })
}

// renames is each line of 0.5 with the lines that do the same in 0.6.
func renames() map[string][]string {
	out := map[string][]string{}
	for _, r := range rows {
		if r.Kind != Command && r.Kind != Flag || r.New == "" || strings.HasPrefix(r.Old, "-") {
			continue
		}
		for _, tail := range []string{"", " web --now", " --json"} {
			old := formOf(r.Old)
			if old.named && tail != "" || old.flag != "" && strings.HasPrefix(tail, " w") {
				continue
			}
			named := strings.NewReplacer("<name>", "hub", "<team>", "core")
			line := "skein " + named.Replace(r.Old) + tail
			for _, now := range []string{r.New, r.Also} {
				if now == "" || strings.HasPrefix(tail, " w") && (now == "agent" || now == r.Also && strings.HasPrefix(now, fleetNoun)) {
					continue // one agent's line is no fleet's, and a noun alone takes no name
				}
				if old.words[0] == "lead" { // the lead's name moves behind the flag
					line, now = "skein lead hub --team core", "team update core --lead hub"
				}
				out[line] = append(out[line], "skein "+named.Replace(now)+tail)
			}
		}
	}
	return out
}

// Whatever a deny rule held of an old command it holds of the new one,
// wherever its * stands: over any run of the line, and with a second one
// before or after it.
//
// What it costs when this fails: a command a rule stopped runs from the day
// of the upgrade, under its new name, and nobody is told.
func TestADenyHoldsTheNewNameWhereverItsStarStands(t *testing.T) {
	t.Parallel()
	checked, lost := 0, 0
	known := map[string][]string{} // many lines share a rule
	for old, news := range renames() {
		for i := 0; i <= len(old); i++ {
			for j := i; j <= len(old); j++ {
				pat := old[:i] + "*" + old[j:]
				for _, p := range []string{pat, "*" + pat, pat + "*"} {
					if !strings.Contains(strings.ToLower(p), "skein") {
						continue // it names no program whole, and TestADenyHoldsTheNewNameHoweverItWritesTheProgram has those
					}
					rule := "Bash(" + p + ")"
					held, ok := known[rule]
					if !ok {
						held = append([]string{rule}, Denied(rule)...)
						known[rule] = held
					}
					for _, now := range news {
						checked++
						if !matched(held, now) {
							if lost++; lost < 20 {
								t.Errorf("%s held %q, and %q runs, of %q", rule, old, now, held)
							}
						}
					}
				}
			}
		}
	}
	if checked < 10000 || lost > 0 {
		t.Errorf("%d checked, %d lost", checked, lost)
	}
}

// The gate reads a * within one word, so its rules are translated as it
// reads them: a * over any words of a line, and over any part of one word,
// holds the new name.
//
// What it costs when this fails: a [rules] line that asks a person before
// skein stop lets skein agent stop through unasked.
func TestAGateRuleHoldsTheNewNameWhereverItsStarStands(t *testing.T) {
	t.Parallel()
	checked, lost := 0, 0
	for old, news := range renames() {
		var pats []string
		w := strings.Fields(old)
		for i := range len(w) + 1 {
			for j := i; j <= len(w); j++ {
				pats = append(pats, strings.Join(slices.Concat(w[:i], []string{"*"}, w[j:]), " "))
			}
		}
		for i := 1; i < len(w); i++ {
			for a := range len(w[i]) + 1 {
				for b := a; b <= len(w[i]); b++ {
					if g := w[i][:a] + "*" + w[i][b:]; g != "*" {
						pats = append(pats, strings.Join(slices.Concat(w[:i], []string{g}, w[i+1:]), " "))
					}
				}
			}
		}
		for _, p := range pats {
			for _, q := range []string{p, p + " *"} {
				held := append([]string{q}, DeniedWords(q)...)
				for _, now := range news {
					checked++
					if !gated(held, now) {
						if lost++; lost < 20 {
							t.Errorf("%q held %q, and %q runs, of %q", q, old, now, held)
						}
					}
				}
			}
		}
	}
	if checked < 5000 || lost > 0 {
		t.Errorf("%d checked, %d lost", checked, lost)
	}
}

// A rule holds the new names with its program written any way a shell takes
// one, with a flag before the command, and with a * for part of either.
//
// What it costs when this fails: a rule written with skein's full path, as a
// Windows roster has it, stops nothing after the upgrade.
func TestADenyHoldsTheNewNameHoweverItWritesTheProgram(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ rule, line string }{
		{`"C:/skein/skein.exe" stop*`, `"C:/skein/skein.exe" agent stop web`},
		{`"C:/skein/skein.exe" stop*`, `"C:/skein/skein.exe" fleet stop`},
		{`'/box/skein' stop *`, `'/box/skein' agent stop web`},
		{`*skein.exe" stop*`, `"C:/skein/skein.exe" agent stop web`},
		{`SKEIN.EXE stop*`, `SKEIN.EXE agent stop web`},
		{`skein* down*`, "skein fleet stop"},
		{`skein* down*`, "skein --fleet acme fleet stop"},
		{`skein up*--watch*`, "skein fleet start --fleet acme"},
		{`skein send*hub*`, "skein agent send hub hi"},
		{`skein --project* stop*`, "skein --fleet acme agent stop web"},
		{`sk* stop*`, "skein agent stop web"},
	} {
		rule := "Bash(" + c.rule + ")"
		if held := append([]string{rule}, Denied(rule)...); !matched(held, c.line) {
			t.Errorf("%s: %q runs, of %q", rule, c.line, held)
		}
	}
	for _, c := range []struct{ pattern, line string }{
		{"skein *stop* *", "skein agent stop web"},
		{"skein *stop* *", "skein fleet stop"},
		{"/box/skein stop *", "/box/skein agent stop web"},
		{"skein * down *", "skein --fleet acme fleet stop"},
	} {
		if held := append([]string{c.pattern}, DeniedWords(c.pattern)...); !gated(held, c.line) {
			t.Errorf("%q: %q runs, of %q", c.pattern, c.line, held)
		}
	}
}

// A rule that holds a 0.6 command as well as an old one is not replaced by
// what it says under the new names, and a rule on a 0.6 command alone says
// nothing more.
//
// What it costs when this fails: check tells a person to write a rule that
// lets through a command the one they had stops.
func TestARuleOnACommand06HasIsNotReplaced(t *testing.T) {
	t.Parallel()
	for rule, want := range map[string]bool{
		"Bash(skein stop*)": true, "Bash(skein up*)": true, "Bash(skein release*)": true, `Bash("C:/skein/skein.exe" stop*)`: true,
		"Bash(* --project prod*)": false, "Bash(skein job * --project prod*)": false, "Bash(skein * --project prod*)": false, "Bash(skein doctor --project prod*)": true, "Bash(*skein stop*)": false, "Bash(env skein stop*)": false, "Bash(skein status*)": false,
		"Bash(skein *stop*)": false, "Bash(skein* down*)": false, "Bash(skein team list*)": false, "Bash(skein *)": false,
	} {
		if now := Denied(rule); Replaces(rule, now) != want {
			t.Errorf("%s: Replaces is %v, with %q", rule, !want, now)
		}
	}
	for _, rule := range []string{"Bash(skein team list)", "Bash(skein team update*)", "Bash(skein agent stop*)", "Bash(skein engine stop*)", "Bash(git push --force*)", "Bash(git *-n*)", "Bash(make up*)", "Bash(*)", "Bash(gcloud * --project prod*)", "Bash(gcloud --project prod skein-app*)", "Edit(*setup*)", "Read(*status*)", "WebFetch(skein up*)", "Bash(skein *engine stop --with-agents*)", "Bash()", "Bash( )", "Bash", ""} {
		if now := Denied(rule); len(now) != 0 {
			t.Errorf("%s names nothing retired, and became %q", rule, now)
		}
	}
}

// A rule whose * could be a flag before an old command holds the new one with
// a flag before its noun, and between its noun and its verb, and no rule
// takes a command that only stands behind the same noun.
//
// What it costs when this fails: skein agent --fleet acme pause web runs past
// a rule that held skein --project acme park web, or an agent denied skein
// status can send no message.
func TestADenyHoldsAFlagBetweenANounAndItsVerb(t *testing.T) {
	t.Parallel()
	pause := []string{"skein agent --fleet acme pause web", "skein --fleet acme agent pause web", "skein agent pause web", "skein agent -q pause web"}
	stop := []string{"skein fleet --fleet acme stop", "skein --fleet acme fleet stop", "skein fleet stop"}
	for _, c := range []struct {
		pattern      string
		denied, runs []string
	}{
		{"skein * park *", pause, []string{"skein agent send web hi", "skein agent start web"}},
		{"skein *park*", pause, []string{"skein agent send web hi"}},
		{"*skein* park*", pause, []string{"skein agent stop web"}},
		{"* park*", pause, nil},
		{"skein* down*", stop, []string{"skein fleet show", "skein fleet --fleet acme start"}},
		{"skein -* stop*", []string{"skein agent --fleet acme stop web", "skein --fleet acme agent stop web"}, []string{"skein agent start web"}},
		{"skein --project acme stop*", []string{"skein agent --fleet acme stop web", "skein --fleet acme agent stop web"}, []string{"skein agent --fleet other stop web"}},
		{"skein config* show*", []string{"skein agent --fleet acme show web", "skein agent show web"}, []string{"skein agent send web hi"}},
		{"skein * release*", []string{"skein agent --fleet acme send --held web"}, []string{"skein agent --fleet acme send web hi"}},
		{"skein status*", []string{"skein agent", "skein agent --json", "skein agent --unmanaged", "skein agent list --json"}, []string{"skein agent --json send web hi", "skein agent -q send web hi", "skein agent --fleet acme send web hi"}},
		{"skein * status*", []string{"skein fleet --fleet acme show", "skein agent"}, []string{"skein agent --fleet acme send web hi"}},
		{"skein * projects*", []string{"skein fleet --fleet acme list", "skein fleet --json"}, []string{"skein fleet --fleet acme show --json"}},
		{"skein status --json*", []string{"skein agent --json"}, []string{"skein agent --json send web hi", "skein agent"}},
		{"skein projects*", []string{"skein fleet", "skein fleet --json"}, []string{"skein fleet --json start", "skein fleet --fleet acme show"}},
	} {
		rule := "Bash(" + c.pattern + ")"
		held := append([]string{rule}, Denied(rule)...)
		for _, l := range c.denied {
			if !matched(held, l) {
				t.Errorf("%s: %q runs, of %q", rule, l, held)
			}
		}
		for _, l := range c.runs {
			if matched(held, l) {
				t.Errorf("%s: %q is denied, by %q", rule, l, held)
			}
		}
	}
	for _, c := range []struct {
		pattern      string
		denied, runs []string
	}{
		{"skein * park *", pause, []string{"skein agent send web hi"}},
		{"* park *", pause, nil},
		{"skein * down *", stop, []string{"skein fleet show"}},
		{"skein status *", []string{"skein agent", "skein agent --json"}, []string{"skein agent --json send web hi", "skein agent --fleet acme send web hi"}},
	} {
		held := append([]string{c.pattern}, DeniedWords(c.pattern)...)
		for _, l := range c.denied {
			if !gated(held, l) {
				t.Errorf("%q: %q runs, of %q", c.pattern, l, held)
			}
		}
		for _, l := range c.runs {
			if gated(held, l) {
				t.Errorf("%q: %q is gated, by %q", c.pattern, l, held)
			}
		}
	}
}

// Once a list has the rules its old ones asked for, none is asked for again,
// wherever the old rule has its *.
//
// What it costs when this fails: a person writes what skein fleet check asked
// for, and it warns again, naming the new rules themselves as renamed.
func TestNothingIsMissingOnceARuleIsWritten(t *testing.T) {
	t.Parallel()
	red := 0
	for _, row := range rows {
		if row.Kind != Command || row.New == "" {
			continue
		}
		old := strings.NewReplacer("<name>", "web", "<team>", "core").Replace(row.Old)
		for _, p := range []string{"skein " + old + "*", "skein *" + old + "*", "skein * " + old + " *"} {
			rule := "Bash(" + p + ")"
			by := append([]string{rule}, Denied(rule)...)
			for i, now := range Missing(by) {
				if len(now) > 0 {
					if red++; red < 12 {
						t.Errorf("with %q, %s still asks for %q", by, by[i], now)
					}
				}
			}
			if !Replaces(rule, by[1:]) {
				continue
			}
			for i, now := range Missing(by[1:]) { // written in its place
				if len(now) > 0 {
					if red++; red < 12 {
						t.Errorf("with %q in place of %s, %s still asks for %q", by[1:], rule, by[i+1], now)
					}
				}
			}
		}
	}
	if red > 0 {
		t.Errorf("%d in all", red)
	}
}

// A noun's list is read under its old names with any flags, and a verb
// behind the same flags is not.
//
// What it costs when this fails: skein agent --fleet acme runs past a deny of
// skein status, or a message to an agent is refused as one.
func TestANounsListIsReadUnderItsOldNames(t *testing.T) {
	t.Parallel()
	for line, want := range map[string]string{
		"skein agent --fleet acme --json":      "skein status --fleet acme --json",
		"/box/skein.exe --fleet acme agent":    "/box/skein.exe --fleet acme status",
		"skein fleet -q":                       "skein projects -q",
		"skein agent --fleet acme list --json": "skein status --fleet acme --json",
		"skein agent --fleet acme send web":    "",
		"skein agent --json send web":          "",
		"git agent":                            "",
		"skein":                                "",
		"skein --fleet":                        "",
		"skein agent --team core":              "skein status --team core",
		"skein agent --team core send web":     "",
	} {
		got := Listed(strings.Fields(line))
		if want == "" && len(got) > 0 || want != "" && !slices.ContainsFunc(got, func(g []string) bool { return strings.Join(g, " ") == want }) {
			t.Errorf("%s is read as %q, not %q", line, got, want)
		}
	}
}

func BenchmarkDenied(b *testing.B) {
	for _, rule := range []string{"Bash(git push --force*)", "Bash(skein stop*)", "Bash(*stop* --now*)"} {
		b.Run(rule, func(b *testing.B) {
			for b.Loop() {
				Denied(rule)
			}
		})
	}
}

// A deny that names --apply holds the command without it too, since the
// command now acts with no such word, and one that is about no command of
// skein's is left as it is.
//
// What it costs when this fails: a roster that denied "skein agent stop *
// --apply*" lets its agent stop a teammate the day --apply goes.
func TestADenyOnApplyHoldsTheCommandWithoutIt(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ rule, line string }{
		{"skein agent stop * --apply*", "skein agent stop web"},
		{"skein stop * --apply", "skein agent stop web"},
		{"skein stop * --apply", "skein fleet stop"},
		{"skein fleet stop --apply", "skein fleet stop"},
		{"skein * --apply*", "skein agent stop web"},
	} {
		rule := "Bash(" + c.rule + ")"
		if held := append([]string{rule}, Denied(rule)...); !matched(held, c.line) {
			t.Errorf("%s: %q runs, of %q", rule, c.line, held)
		}
		if held := append([]string{c.rule}, DeniedWords(c.rule)...); !gated(held, c.line) {
			t.Errorf("%q: %q runs past the gate, of %q", c.rule, c.line, held)
		}
	}
	for _, rule := range []string{"*--apply*", "terraform --apply*", "skein job heavy-test -- tofu --apply*"} {
		if more := Denied("Bash(" + rule + ")"); len(more) != 0 {
			t.Errorf("Bash(%s) is held as %q too", rule, more)
		}
		if more := DeniedWords(rule); len(more) != 0 {
			t.Errorf("%q is held as %q too", rule, more)
		}
	}
}
