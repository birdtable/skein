package dir

import (
	"slices"
	"testing"

	"github.com/birdtable/go-shell/shell"
)

// TestAPushWhoseRepoIsSetAsideIsUnknown: GIT_DIR, GIT_WORK_TREE, GIT_COMMON_DIR and env's -C
// each send git to a repo that is not the folder's, and the shell's reading takes them off the
// command, so the push was judged in the session's own folder.
func TestAPushWhoseRepoIsSetAsideIsUnknown(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, line string
		unknown    bool
	}{
		{"GIT_DIR before git", "GIT_DIR=/o/.git git push", true},
		{"GIT_DIR quoted", `GIT_DIR="/o x/.git" git push`, true},
		{"GIT_WORK_TREE before git", "GIT_WORK_TREE=/o git push", true},
		{"GIT_COMMON_DIR before git", "GIT_COMMON_DIR=/o/.git git push", true},
		{"GIT_DIR as env's word", "env GIT_DIR=/o/.git git push", true},
		{"GIT_DIR exported", "export GIT_DIR=/o/.git && git push", true},
		{"GIT_DIR declared", "declare -x GIT_DIR=/o/.git; git push", true},
		{"GIT_DIR under set -a", "set -a; GIT_DIR=/o/.git; git push", true},
		{"set -o allexport", "set -o allexport; git push", true},
		{"GIT_DIR of a value the shell expands", "GIT_DIR=$d git push", true},
		{"GIT_DIR appended", "GIT_DIR+=/o/.git git push", true},
		{"a name the shell expands", `env "$v=/o/.git" git push`, true},
		{"GIT_DIR on a function's call", "f() { git push; }; GIT_DIR=/o/.git f", true},
		{"GIT_DIR before a skein job", "GIT_DIR=/o/.git skein job a -- git push", true},
		{"sudo -D", "sudo -D /o git push", true},
		{"sudo --chdir", "sudo --chdir=/o git push", true},
		{"sudo as another user", "sudo -u deploy git push", false},
		{"another variable exported", "export X=$y; git push", false},
		{"set -e", "set -euo pipefail; git push", false},
		{"GIT_DIR before a shell", `GIT_DIR=/o/.git sh -c 'git push'`, true},
		{"GIT_DIR in a shell's script", `bash -c 'GIT_DIR=/o/.git git push'`, true},
		{"GIT_DIR in eval", `eval "GIT_DIR=/o/.git git push"`, true},
		{"env -C", "env -C /o git push", true},
		{"env -C joined", "env -C/o git push", true},
		{"env's short options together", "env -iC /o git push", true},
		{"env --chdir", "env --chdir /o git push", true},
		{"env --chdir=", "env --chdir=/o git push", true},
		{"env behind a wrapper", "timeout 60 env -C /o git push", true},
		{"env by its path", "/box/bin/env -C /o git.exe push", true},
		{"git by a backslash path", `GIT_DIR=/o/.git 'C:\Git\bin\git.exe' push`, true},
		{"another variable", "GIT_TRACE=1 git push", false},
		{"env with another option", "env -u GIT_DIR git push", false},
		{"the name in a message", `git commit -m "GIT_DIR=x env -C y" && git push`, false},
		{"GIT_DIR before another program", "GIT_DIR=/o/.git make docs && git push", true},
		{"env.exe -C", "env.exe -C /o git push", true},
		{"env by a backslash path", `'C:\tools\ENV' -C /o git push`, true},
		{"Sudo -D", "Sudo -D /o git push", true},
		{"sudo run -D", "sudo run -D /o git push", true},
		{"sudo run", "sudo run git push", false},
		// Windows knows a variable by its name in any case
		{"git_dir in small letters", "git_dir=/o/.git git push", true},
		// a word the shell splits may hold a wrapper of its own
		{"timeout of words the shell expands", "timeout $T git push", true},
		{"sudo of words the shell expands", "sudo -u $U git push", true},
		{"timeout as written", "timeout 60 git push", false},
		// where the shell's name is one the line expands, nothing says the script is read here
		{"a shell the line expands", "$x/bash -c 'git push'", true},
		{"a shell the line expands, by busybox", "busybox $x/sh -c 'git push'", true},
		{"eval by a path the line expands", "$x/eval 'git push'", true},
		{"a script the line expands the name of", "bash $x/sh && git push", false},
		{"a shell of a path as written", "/box/bin/bash -c 'git push'", false},
		{"another program the line expands", "$x/bin/lint && git push", false},
		{"env -C before another program", "env -C /o ls && git push", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cmds, err := Of(shell.SystemUnix, "/w", tc.line)
			if err != nil {
				t.Fatalf("%q: %v", tc.line, err)
			}
			i := slices.IndexFunc(cmds, func(c Command) bool { return c.Words[0] == "git" && slices.Contains(c.Words, "push") })
			if i < 0 {
				t.Fatalf("%q: no push in %v", tc.line, cmds)
			}
			if got := cmds[i].Unknown != ""; got != tc.unknown {
				t.Errorf("%q: unknown %q, want unknown %v", tc.line, cmds[i].Unknown, tc.unknown)
			}
		})
	}
}
