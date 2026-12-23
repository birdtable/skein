package spec

import (
	"os/exec"
	"slices"
	"strings"
	"testing"
)

// A command run narrowed makes nothing its group or others can write, where
// it is started under umask 0002, as a tmux server begun in a Debian login is;
// a umask that masks more is kept; and the command gets its words as they are.
//
// What it costs when this fails: an agent's files are group-writable, and any
// account of the group changes the code it commits and pushes.
func TestANarrowedCommandSharesNoWrite(t *testing.T) {
	t.Parallel()
	for umask, want := range map[string]string{"0002": "22", "0000": "22", "0022": "22", "0077": "77"} {
		argv := Narrowed([]string{"sh", "-c", `umask; printf '%s\n' "$@"`, "sh", "a  b", `$HOME "x"`, ""})
		out, err := exec.CommandContext(t.Context(), "sh", append([]string{"-c", "umask " + umask + `; exec "$@"`, "sh"}, argv...)...).CombinedOutput() //nolint:gosec // the test's own words, run by the shell under test
		if err != nil {
			t.Fatalf("under %s: %v: %s", umask, err, out)
		}
		got := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
		if strings.TrimLeft(got[0], "0") != want || !slices.Equal(got[1:], []string{"a  b", `$HOME "x"`, ""}) {
			t.Errorf("under %s: %q, want umask %s and its words", umask, got, want)
		}
	}
	if got := Narrowed(nil); len(got) != 0 {
		t.Errorf("nothing to run, narrowed: %q", got)
	}
}

// Unnarrowed takes the words Narrowed put before a command out of a longer
// line, and leaves a line without them as it is.
//
// What it costs when this fails: a Windows PC's session starts through a sh
// that may not be there, and dies at once.
func TestUnnarrowedIsTheLineWithoutTheWords(t *testing.T) {
	t.Parallel()
	head, cmd := []string{"tmux", "new-session", "--", "env", "-u", "X"}, []string{"claude", "--", "umask g-w,o-w"}
	if got, want := Unnarrowed(slices.Concat(head, Narrowed(cmd))), slices.Concat(head, cmd); !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
	if plain := slices.Concat(head, cmd); !slices.Equal(Unnarrowed(plain), plain) {
		t.Errorf("a plain line changed: %q", Unnarrowed(plain))
	}
}
