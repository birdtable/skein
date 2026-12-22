package gate

import "testing"

// TestGitIsOneNameToARule: git, git.exe, git by a quoted whole path and GIT are one rule.
func TestGitIsOneNameToARule(t *testing.T) {
	t.Parallel()
	for _, line := range []string{
		"git push origin x",
		"git.exe push origin x",
		`'C:\Program Files\Git\cmd\git.exe' push origin x`,
		`"/c/Program Files/Git/cmd/git.exe" push origin x`,
		"GIT push origin x",
		`'C:\Git\cmd\GIT' push origin x`,
		"/usr/bin/Git push origin x",
	} {
		rule, words, err := Gated([]string{"git push *"}, line)
		if err != nil || rule == "" || len(words) < 2 || words[0] != "git" {
			t.Errorf("%q: rule %q words %q err %v, want the push gated as git's", line, rule, words, err)
		}
	}
}

func TestMisnamed(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, line string
		held       bool
	}{
		{"a wrapper's .exe", "env.exe git status", true},
		{"a wrapper by a backslash path", `'C:\tools\env.exe' git status`, true},
		{"a backslash path with no .exe", `'C:\tools\timeout' 5 git status`, true},
		{"a wrapper in other case", "ENV git status", true},
		{"a shell's .exe", `bash.exe -c "git status"`, true},
		{"a heredoc to a shell's .exe", "bash.exe <<'E'\ngit status\nE", true},
		{"behind a wrapper that is read", "env sh.exe -c x", true},
		{"inside a shell that is read", `bash -c 'Sudo git status'`, true},
		{"inside a skein job", "skein job push -- env.exe git status", true},
		{"a wrapper by its path", "/usr/bin/env git status", false},
		{"a shell", `bash -c "git status"`, false},
		{"another program's .exe", "gh.exe pr list && git.exe status", false},
		{"the name as an argument", "echo env.exe", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := Misnamed(tc.line); (got != "") != tc.held {
				t.Errorf("%q: %q, want held %v", tc.line, got, tc.held)
			}
		})
	}
}
