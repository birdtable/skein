package gate

import "testing"

// A gated command is gated by whichever name its program goes by: git.exe,
// in any case and by its whole path, is git, and gh.exe is gh. A rule may be
// written with the .exe too.
//
// What it costs when this fails: on Windows a push the phase holds goes out
// because the line said git.exe.
func TestAWindowsProgramsNameIsGatedAsItsOwn(t *testing.T) {
	t.Parallel()
	pushes, merges, kills, builds := "git push *", "gh pr merge *", "taskkill.exe *", "C:/*/MSBuild *"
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
		{"taskkill.exe //F //IM node", kills},
		{"taskkill //F //IM node", kills},
		{"C:/Tools/MSBuild.exe site.sln", builds},
	} {
		if rule, _, err := Gated([]string{pushes, merges, kills, builds}, c.line); err != nil || rule != c.rule {
			t.Errorf("%q: gated by %q (%v), want %q", c.line, rule, err, c.rule)
		}
	}
}

// A line no shell reads is held where it names a gated program with .exe.
//
// What it costs when this fails: on Windows a push goes out behind a line the
// gate cannot read.
func TestAnUnreadLineHoldsAWindowsProgramsName(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ line, rule string }{
		{"git push origin main && (", "git push *"},
		{"git.exe push origin main && (", "git push *"},
		{`"C:\tools\git\cmd\GIT.EXE" push && (`, "git push *"},
		{"git.exe status && (", ""},
	} {
		rule, _, err := Gated([]string{"git push *"}, c.line)
		if err == nil {
			t.Fatalf("%q was read, so it proves nothing here", c.line)
		}
		if rule != c.rule {
			t.Errorf("%q: held by %q, want %q", c.line, rule, c.rule)
		}
	}
}
