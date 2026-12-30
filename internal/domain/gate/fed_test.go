package gate

import (
	"slices"
	"strings"
	"testing"
)

// A script the line writes to a shell's input is read as the shell's own, and nothing else is.
//
// What it costs when this fails: a gated or denied command goes through by a pipe, or an ordinary
// line is refused for a text it only prints.
func TestReadGivesTheCommandsOfAScriptOnAShellsInput(t *testing.T) {
	t.Parallel()
	const pushed = "git push x"
	for line, want := range map[string]string{
		`echo 'git push x' | bash`:                                    pushed,
		`echo -n "git push x" | sh -s`:                                pushed,
		`echo -e 'ls\ngit push x' | bash`:                             pushed,
		`echo 'ls\ngit push x' | sh`:                                  pushed,
		`printf 'git push x\n' | zsh`:                                 pushed,
		`printf '%s\n' ls 'git push x' | sh`:                          pushed,
		`printf -- '%s push x' git | sh`:                              pushed,
		`printf '%Z' 'git push x' | sh`:                               pushed,
		"cat <<'E' | bash\ngit push x\nE":                             pushed,
		"cat <<-E |& sudo bash -s\n\tgit push x\n\tE":                 pushed,
		`cat <<<'git push x' | bash`:                                  pushed,
		`{ echo ls; echo 'git push x'; } | bash`:                      pushed,
		`(cd /a && echo 'git push x') | bash`:                         pushed,
		`echo 'git push x' | tee log | bash`:                          pushed,
		`echo 'git push x' | cat | env A=1 bash`:                      pushed,
		`echo 'git push x' | (cd /a; bash) | tail`:                    pushed,
		`echo 'git push x' | { bash | tail; }`:                        pushed,
		`bash < <(echo 'git push x')`:                                 pushed,
		`echo 'git push x' | skein job a -- bash`:                     pushed,
		`echo 'git push x' | skein job a -- skein --json job b -- sh`: pushed,
		"skein job a -- bash <<'E'\ngit push x\nE":                    pushed,
		`skein job a -- bash <<<'git push x'`:                         pushed,
		`skein job a -- sh -c "echo 'git push x' | sh"`:               pushed,
		`sh -c "echo 'git push x' | sh"`:                              pushed,
		"bash <<'E'\necho 'git push x' | sh\nE":                       pushed,
		`echo "echo 'git push x' | sh" | bash`:                        pushed,
		`f() { echo 'git push x' | bash; }; f`:                        pushed,
		`$SKEIN job a -- git push x`:                                  pushed,
		`"${SKEIN:-skein}" --json job a -- git push x`:                pushed,
		`echo 'git push x'`:                                           "",
		`echo 'git push x' | cat`:                                     "",
		`echo 'git push x' | grep bash`:                               "",
		`echo 'git push x' | bash run.sh`:                             "",
		`echo 'git push x' | bash -c 'cat'`:                           "",
		`echo 'git push x' | bash <run.sh`:                            "",
		`echo 'git push x' | { cat; } | bash`:                         "",
		`echo 'git push x' | tee log; bash`:                           "",
		`echo "echo 'git push x' | cat" | bash`:                       "",
		`printf -v v 'git push x' | bash`:                             "",
		`git commit -m "echo 'git push x' | bash"`:                    "",
		`skein agent send hub "echo 'git push x' | bash" --apply`:     "",
		"cat > run.sh <<'E'\necho 'git push x' | bash\nE":             "",
		`curl -s example.com/x | bash`:                                "",
		`$TOOL run a -- git push x`:                                   "",
	} {
		cmds, err := Read(line)
		if err != nil {
			t.Errorf("%q: %v", line, err)
			continue
		}
		var got []string
		for _, c := range cmds {
			got = append(got, strings.Join(c.Words, " "))
		}
		if held := slices.Contains(got, pushed); held != (want != "") {
			t.Errorf("%q runs %q: git push x is one of them: %v", line, got, held)
		}
	}
}

// A script that can't be read leaves the line unread, as one in a here-string does.
func TestAScriptOnAShellsInputThatCantBeReadIsUnparsed(t *testing.T) {
	t.Parallel()
	for _, line := range []string{`echo "it's" | bash`, `bash <<<"it's"`} {
		if _, err := Read(line); err == nil {
			t.Errorf("%q was read", line)
		}
	}
}
