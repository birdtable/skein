package cmd

import (
	"encoding/json"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/adapters/runtime/claude"
	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/kernel/retired"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// harnessRules is the permissions Claude is started with for an agent whose
// own file is file.
func harnessRules(t *testing.T, file string) (allow, deny []string) {
	t.Helper()
	dir := isolate.TempDir(t)
	writeFile(t, filepath.Join(dir, "skein.toml"), asleepRoster)
	writeFile(t, filepath.Join(dir, "agents", "builder.toml"), file)
	tr, err := rostertree.Load(rostertree.Paths{Roster: filepath.Join(dir, "skein.toml")})
	if err != nil {
		t.Fatalf("%s: %v", file, err)
	}
	e, err := tr.Resolve("builder")
	if err != nil {
		t.Fatal(err)
	}
	b, err := claude.SettingsFile(spec.SettingsSpec{Allow: e.Allow, Deny: e.Deny})
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Permissions struct{ Allow, Deny []string }
	}
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	return got.Permissions.Allow, got.Permissions.Deny
}

// ruled is whether a rule of rules matches line as Claude matches one: * is
// any run of characters, and a last " *" is no word too.
func ruled(rules []string, line string) bool {
	return slices.ContainsFunc(rules, func(r string) bool {
		pat := strings.TrimSuffix(strings.TrimPrefix(r, "Bash("), ")")
		if cut, ok := strings.CutSuffix(pat, " *"); ok && cut == line {
			return true
		}
		return regexp.MustCompile("^" + strings.ReplaceAll(regexp.QuoteMeta(pat), `\*`, ".*") + "$").MatchString(line)
	})
}

// Each command and flag 0.6 retires, denied under its old name, is denied
// under every new one in the rules Claude is started with, and an allow rule
// on it allows no more than it did.
//
// What it costs when this fails: a planner denied skein stop stops the fleet
// with skein agent stop from the day of the upgrade, and nobody is told.
func TestADenyOnARetiredNameHoldsItsNewOnes(t *testing.T) {
	t.Parallel()
	named := strings.NewReplacer("<name>", "web", "<team>", "core")
	checked := 0
	for _, r := range retired.All() {
		if r.Kind != retired.Command && r.Kind != retired.Flag || r.New == "" || strings.HasPrefix(r.Old, "-") {
			continue
		}
		checked++
		old := "skein " + named.Replace(r.Old)
		// where else a * may stand: retired's TestADenyHoldsTheNewNameWhereverItsStarStands
		rule := "Bash(" + old + "*)"
		allow, deny := harnessRules(t, `allow = ["`+rule+`"]`+"\n"+`deny = ["`+rule+`"]`+"\n")
		lines := []string{old}
		for _, now := range []string{r.New, r.Also} {
			if now == "" {
				continue
			}
			lines = append(lines, "skein "+named.Replace(now))
			if strings.Contains(now, " ") { // a noun alone lists, and applies nothing
				lines = append(lines, "skein "+named.Replace(now)+" --apply")
			}
		}
		for _, l := range lines {
			if !ruled(deny, l) {
				t.Errorf("deny %s: %q runs, of %q", rule, l, deny)
			}
		}
		if !slices.Equal(allow, []string{rule}) {
			t.Errorf("allow %s grew to %q", rule, allow)
		}
	}
	if checked < 40 {
		t.Errorf("%d names checked, so the table was not read whole", checked)
	}
}

// A deny holds the new names of what it named and no other command, with a
// flag, an agent's name or the older fleet flag in it, and one name that is
// two commands now is both.
//
// What it costs when this fails: a rule on one flag or one agent is lost at
// the upgrade, or a deny of skein status takes an agent's messages away.
func TestADenyOnARetiredNameHoldsNoMoreThanItsOwn(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		rule         string
		denied, runs []string
	}{
		{"skein up*", []string{"skein fleet start", "skein fleet start --fleet acme --apply"}, []string{"skein agent start web", "skein fleet show"}},
		{"skein stop*", []string{"skein agent stop web --now", "skein fleet stop --apply"}, []string{"skein agent pause web", "skein agent start web"}},
		{"skein stop:*", []string{"skein agent stop web", "skein fleet stop"}, []string{"skein agent"}},
		{"skein stop --all*", []string{"skein fleet stop", "skein fleet stop --apply"}, []string{"skein agent stop web"}},
		{"skein stop web*", []string{"skein agent stop web --apply"}, []string{"skein agent stop api", "skein fleet stop"}},
		{"skein stop * --all*", []string{"skein fleet stop --apply"}, []string{"skein agent stop web"}},
		{"skein --project acme stop*", []string{"skein --fleet acme agent stop web"}, []string{"skein agent stop web"}},
		{"skein doctor --project*", []string{"skein doctor --fleet acme"}, []string{"skein doctor"}},
		{"SKEIN_PROJECT=* skein up*", []string{"SKEIN_FLEET=acme skein fleet start"}, []string{"skein fleet start"}},
		{"skein status*", []string{"skein agent", "skein agent --json", "skein agent list", "skein fleet show"}, []string{"skein agent send web hi", "skein agent stop web"}},
		{"skein release*", []string{"skein agent send --held", "skein agent send web --held"}, []string{"skein agent send web hi"}},
		{"skein plan*", []string{"skein fleet start -n", "skein fleet start --fleet acme --dry-run", "skein doctor --capacity"}, []string{"skein fleet start --apply", "skein doctor"}},
		{"*skein park*", []string{"cd x && skein agent pause web"}, []string{"skein agent stop web"}},
		{"skein.exe stop*", []string{"skein.exe agent stop web"}, nil},
		{"skein st*", []string{"skein agent stop web", "skein fleet start", "skein agent"}, []string{"skein agent send web hi"}},
	} {
		_, deny := harnessRules(t, "deny = [\"Bash("+c.rule+")\"]\n")
		for _, l := range c.denied {
			if !ruled(deny, l) {
				t.Errorf("deny %s: %q runs, of %q", c.rule, l, deny)
			}
		}
		for _, l := range c.runs {
			if ruled(deny, l) {
				t.Errorf("deny %s: %q is denied, by %q", c.rule, l, deny)
			}
		}
	}
	for _, r := range []string{"skein job heavy-test*", "skein *", "skein agent stop*", "git push --force*", "skein engine stop*"} {
		if _, deny := harnessRules(t, "deny = [\"Bash("+r+")\"]\n"); len(deny) != 1 {
			t.Errorf("deny %s names nothing retired, and became %q", r, deny)
		}
	}
}

// check and a start's plan name a deny rule on a retired name, with its file
// and line and what is denied for it, and check names an allow rule on one.
//
// What it costs when this fails: the old rules stay in the roster, and the
// release that drops the translation drops the denies with it.
func TestCheckAndAStartNameADenyOnARetiredName(t *testing.T) { //nolint:paralleltest // serial: newProject sets the environment
	p := newAsleepProject(t)
	kind := filepath.Join(filepath.Dir(p.file), "agents", "builder.toml")
	writeFile(t, kind, "allow = [\"Bash(skein send *)\"]\ndeny = [\"Bash(skein stop*)\", \"Bash(skein *park*)\", \"Bash(skein team list)\"]\n")
	want := "agents/builder.toml:2: deny Bash(skein stop*) names what 0.6 renamed, so skein also denies Bash(skein agent stop*), Bash(skein fleet stop*): write that in its place"
	out, _ := capture(t, func() int { return Check(p.file) })
	says(t, "check", out, want, "agents/builder.toml:1", "skein send: now skein agent send")
	if strings.Contains(out, "deny Bash(skein team list") {
		t.Errorf("a command 0.6 has is said to be renamed:\n%s", out)
	}
	if strings.Contains(out, "deny Bash(skein send") || strings.Contains(out, "Bash(skein agent send") {
		t.Errorf("an allow rule is given its new name:\n%s", out)
	}
	plan, _ := capture(t, func() int { return Plan(envDirs(t), PlanOptions{File: p.file}) })
	says(t, "a start's plan", plan, "warning: "+want)
}

// Once a kind's list has the rules check asked for beside its old ones, check
// and a start's plan ask for nothing more.
//
// What it costs when this fails: a person does what check said, is warned
// again, and is told the new rules are the renamed ones.
func TestCheckIsQuietOnceTheNewDeniesAreWritten(t *testing.T) { //nolint:paralleltest // serial: capture reads the process's output
	p := newAsleepProject(t)
	kind := filepath.Join(filepath.Dir(p.file), "agents", "builder.toml")
	for _, old := range []string{"Bash(skein *down*)", "Bash(skein stop*)", "Bash(skein status*)", "Bash(skein * park *)"} {
		var list strings.Builder
		for _, r := range append([]string{old}, retired.Denied(old)...) {
			list.WriteString("\"" + r + "\", ")
		}
		writeFile(t, kind, "deny = ["+list.String()+"]\n")
		if out, _ := capture(t, func() int { return Check(p.file) }); strings.Contains(out, "0.6 renamed") {
			t.Errorf("with all of %s written, check still says:\n%s", list.String(), out)
		}
	}
}
