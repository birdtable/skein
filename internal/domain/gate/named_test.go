package gate

import "testing"

// A gated command is gated by whichever name its program goes by: git.exe,
// in any case and by its whole path, is git, and gh.exe is gh.
//
// What it costs when this fails: on Windows a push the phase holds goes out
// because the line said git.exe.
func TestAWindowsProgramsNameIsGatedAsItsOwn(t *testing.T) {
	t.Parallel()
	pushes, merges := "git push *", "gh pr merge *"
	for _, c := range []struct{ line, rule string }{
		{"git.exe push origin main", pushes},
		{"GIT.EXE push", pushes},
		{"/c/tools/git/cmd/git.exe push origin main", pushes},
		{`'C:\tools\git\cmd\git.exe' push origin main`, pushes},
		{"git.exe -C ../shop push", pushes},
		{"gh.exe pr merge 7", merges},
		{"git.exe status", ""},
		{"notgit.exe push", ""},
		{".exe push", ""},
	} {
		if rule, _, err := Gated([]string{pushes, merges}, c.line); err != nil || rule != c.rule {
			t.Errorf("%q: gated by %q (%v), want %q", c.line, rule, err, c.rule)
		}
	}
}
