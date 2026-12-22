package gate

import "testing"

// TestWhatAWrapperOrShellRunsIsReadHoweverItIsNamed: a wrapper and a shell are one program by an
// .exe, a backslash path or another letter case, and what each runs is held as it is alone.
//
// What it costs when this fails: a held push goes through behind env.exe or BASH.
func TestWhatAWrapperOrShellRunsIsReadHoweverItIsNamed(t *testing.T) {
	t.Parallel()
	for _, line := range []string{
		"env.exe git push origin x",
		`'C:\tools\env.exe' git push origin x`,
		`'C:\tools\timeout' 5 git push origin x`,
		"ENV git push origin x",
		`bash.exe -c "git push origin x"`,
		"bash.exe <<'E'\ngit push origin x\nE",
		"env sh.exe -c 'git push origin x'",
		`bash -c 'Sudo git push origin x'`,
		"skein job a -- env.exe git push origin x",
		"SKEIN job a -- git push origin x",
		`'C:\bin\Skein.EXE' job a -- git push origin x`,
		"sudo run git push origin x",
		"$x/bash -c 'git push origin x'",
		"busybox.exe SH -c 'git push origin x'",
		// Windows drops the dots and spaces a name ends in, and a drive may stand before one
		"git.exe. push origin x",
		"C:git push origin x",
	} {
		if rule, words, err := Gated([]string{"git push *"}, line); err != nil || rule == "" || len(words) < 2 || words[0] != "git" {
			t.Errorf("%q: rule %q words %q err %v, want the push gated as git's", line, rule, words, err)
		}
	}
	for _, line := range []string{"echo env.exe git push", "gitk push origin x", "skein.exe send a -- git push"} {
		if rule, _, _ := Gated([]string{"git push *"}, line); rule != "" {
			t.Errorf("%q: gated by %q, want none", line, rule)
		}
	}
	if rule, _, err := Gated([]string{"gh pr merge *"}, "gh.exe. pr merge 4"); err != nil || rule == "" {
		t.Errorf("gh.exe. is not gh to a rule: %q, %v", rule, err)
	}
}

func TestShell(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		words []string
		name  string
		args  int
	}{
		{[]string{"bash"}, "bash", 0},
		{[]string{`C:\Git\bin\BASH.exe`, "-s"}, `C:\Git\bin\BASH.exe`, 1},
		{[]string{"$x/sh"}, "$x/sh", 0},
		{[]string{"busybox", "ash", "-c", "ls"}, "ash", 2},
		{[]string{"busybox"}, "", 0},
		{[]string{"busybox", "ls"}, "", 0},
		{[]string{"bashful"}, "", 0},
		{nil, "", 0},
	} {
		if name, args := Shell(tc.words); name != tc.name || len(args) != tc.args {
			t.Errorf("%q: %q and %q, want %q and %d arguments", tc.words, name, args, tc.name, tc.args)
		}
	}
}
