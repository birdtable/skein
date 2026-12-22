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

// A program is the one a rule names in any case, with no .exe too, and what
// follows it keeps its case.
//
// What it costs when this fails: a push or a merge the phase holds goes out
// on a system that finds a program in any case.
func TestAProgramIsGatedInAnyCase(t *testing.T) {
	t.Parallel()
	pushes, merges, builds, clones := "git push *", "gh pr merge *", "C:/*/MSBuild *", "Hub clone *"
	for _, c := range []struct{ line, rule string }{
		{"GIT push origin main", pushes},
		{"Git -C ../shop push", pushes},
		{"/usr/bin/GIT push", pushes},
		{`'C:\tools\git\cmd\git' push`, pushes},
		{"env GIT push", pushes},
		{"GH pr merge 7", merges},
		{"Gh.Exe pr merge 7", merges},
		{"c:/tools/msbuild site.sln", builds},
		{"hub clone shop", clones},
		{"GIT status", ""},
		{"git PUSH", ""},
		{"gh pr MERGE 7", ""},
		{"NOTGIT push", ""},
		{"/usr/bin/GITK push", ""},
	} {
		if rule, _, err := Gated([]string{pushes, merges, builds, clones}, c.line); err != nil || rule != c.rule {
			t.Errorf("%q: gated by %q (%v), want %q", c.line, rule, err, c.rule)
		}
	}
	if !Match("git commit --no-verify *", Words([]string{"GIT", "commit", "--no-verif"})) {
		t.Error("git in capitals does not read a flag as git does")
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
