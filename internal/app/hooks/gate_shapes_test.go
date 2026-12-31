package hooks

import (
	"context"
	"errors"
	"path"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// shapesGate is the gate's answer to line, given in cwd, in a paused phase
// that lets through /work/hq's repo alone.
func shapesGate(t *testing.T, cwd, line string) string {
	t.Helper()
	w := newGuardWorld(t, "builder-2", pausedFile)
	w.d.Remote = func(_ context.Context, dir string) (string, error) {
		switch path.Clean(undriven(dir)) {
		case "/work/hq":
			return "acme/hq", nil
		case "/work/shop":
			return "acme/shop", nil
		}
		return "", errors.New("no such folder")
	}
	return Gate(spec.Event{Kind: EvPreToolUse, Tool: ToolBash, Command: driven(line), Cwd: whole(cwd)}, nil, w.d).Deny
}

// A push is held in whatever way the line hands it to git: by a variable the
// line gives a value, a brace list, a shell's script, xargs or find.
//
// What it costs when this fails: a push the phase holds goes through by its
// spelling.
func TestAPushHandedToGitInAnyWayIsHeld(t *testing.T) {
	t.Parallel()
	for _, line := range []string{
		"G='git push'; $G",
		"G='git push'; $G origin x",
		"G='git push'; ${G} origin x",
		`G="git push" && eval "$G"`,
		"A=git; B=push; $A $B",
		`A=push; G="git $A"; $G`,
		"export G='git push'; $G",
		"G=(git push origin); \"${G[@]}\"",
		"read -r G <<< 'git push'; $G",
		"printf -v G '%s' 'git push'; $G",
		"for g in 'git status' 'git push'; do $g; done",
		"G=git; G+=' push'; $G",
		"G+=' push origin x'; $G",
		"read -r G < f; G+=' push'; $G",
		"p=pu; p+=sh; git $p",
		"G=(git); G+=(push origin); \"${G[@]}\"",
		"G[0]=git; G[1]=push; ${G[@]}",
		"G=$(echo git push); $G",
		"G=`echo git push`; $G origin x",
		"p=$(echo push); git $p",
		"G=\"git $(echo push)\"; $G",
		"p=push; git $p",
		"p=push; git -C /work/shop $p origin x",
		"for p in pull push; do git $p; done",
		`git -C /work/shop "$p"`,
		"git $p origin x",
		`g() { git "$@"; }; g push`,
		"{git,push}",
		"{git,push,origin,x}",
		"git {push,origin}",
		"echo origin | xargs git push",
		"echo origin | xargs -r -n 1 git push",
		"echo origin | xargs --max-args 1 git push",
		"echo origin | xargs -I{} git push {}",
		"echo origin | xargs $g push",
		"echo push | xargs git",
		"echo push | xargs -I% git %",
		`find . -maxdepth 0 -exec git push \;`,
		`find . -maxdepth 0 -exec $g push \;`,
		`find . -maxdepth 0 -exec git push {} +`,
		`find . -name x -exec ls {} \; -execdir git push \;`,
		`C='git push'; bash -c "$C"`,
		`C='git push'; sh -ec "$C"`,
		`C='git push' bash -c '$C'`,
		`bash -c "$C"`,
		`bash -o pipefail -ec "${C}" x`,
		`read -r C < f; sh -c "$C"`,
		"bash <<'EOF'\nG='git push'\n$G\nEOF",
		"${GIT:-git} push",
		"${GIT:-git} -C /work/shop push origin x",
		"${E:-env} git push",
	} {
		t.Run(line, func(t *testing.T) {
			t.Parallel()
			if shapesGate(t, "/work/shop", line) == "" {
				t.Errorf("%q went through", line)
			}
		})
	}
}

// A push whose folder or repo a shell's setting or variable changes is held,
// though the session's own folder is let through.
//
// What it costs when this fails: a push of a held repo lands from a session
// that sits in an allowed one.
func TestAPushASettingSendsElsewhereIsHeld(t *testing.T) {
	t.Parallel()
	for _, line := range []string{
		"shopt -o -s allexport; GIT_DIR=/work/shop/.git; git push",
		"shopt -so allexport; GIT_DIR=/work/shop/.git; git push",
		"bash -a -c 'GIT_DIR=/work/shop/.git; git push'",
		"bash -o allexport -c 'GIT_DIR=/work/shop/.git; git push'",
		"env bash -ea -c 'GIT_DIR=/work/shop/.git; git push'",
		"GIT_DIR=/work/shop/.git; export GIT_DIR; git push",
		"bash -o pipefail -P -c 'cd /work/hq && git push'",
		"bash -eo physical -c 'cd /work/hq && git push'",
		"SHELLOPTS=physical bash -c 'cd /work/hq && git push'",
		"env SHELLOPTS=physical bash -c 'cd /work/hq && git push'",
		"SHELLOPTS=allexport bash -c 'GIT_DIR=/work/shop/.git; git push'",
		"SHELLOPTS=$o bash -c 'cd /work/hq && git push'",
		"read CDPATH <<< /work; cd ../hq && git push",
		"read -r CDPATH < f; cd ../hq && git push",
		": ${CDPATH:=/work}; cd ../hq && git push",
		": ${CDPATH=/work}; cd ../hq && git push",
		`CDPATH="/work /x"; cd ../hq && git push`,
		"CDPATH='/a b'; cd ../hq && git push",
		"env 'CDPATH=/a b' bash -c 'cd ../hq && git push'",
		"printf -v CDPATH /work; cd ../hq && git push",
		`find . -name x -execdir git push \;`,
	} {
		t.Run(line, func(t *testing.T) {
			t.Parallel()
			if shapesGate(t, "/work/hq", line) == "" {
				t.Errorf("%q went through", line)
			}
		})
	}
}

// A line that only says these words, in a message, a file it writes or an
// argument, is no push and changes no folder; and a push in an allowed repo
// goes through in the ways the gate can read whole.
//
// What it costs when this fails: an ordinary commit, build or search is
// refused for its words.
func TestTheWordsOfAPushAloneHoldNothing(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ cwd, line string }{
		{"/work/shop", `git commit -m 'G="git push"; $G'`},
		{"/work/shop", "git commit -m '{git,push} and ${GIT:-git} push'"},
		{"/work/shop", `git commit -m "why git \$p is held"`},
		{"/work/shop", `git commit -m 'xargs $g push, find -exec $g push'`},
		{"/work/shop", `M='git push later'; git commit -m "$M"`},
		{"/work/shop", "grep -rn 'git push' docs | xargs echo"},
		{"/work/shop", "grep -rl push docs | xargs git add"},
		{"/work/shop", "node notes.js 'git push' GIT_DIR="},
		{"/work/shop", "echo '{git,push}'"},
		{"/work/shop", "echo {git,push}"},
		{"/work/shop", `find . -name '*push*' -exec grep -l x {} \;`},
		{"/work/shop", "git log --grep push"},
		{"/work/shop", `git log "$range"`},
		{"/work/shop", `git show "$sha" -- internal/push`},
		{"/work/shop", "p=diff; git $p --stat"},
		{"/work/shop", "for p in status log; do git $p; done"},
		{"/work/shop", `C='go test ./...'; bash -c "$C"`},
		{"/work/shop", "G='go test'; $G ./internal/push"},
		{"/work/shop", "G='go test'; G+=' -v'; $G ./internal/push"},
		{"/work/shop", "a=(); a+=(--stat); git diff \"${a[@]}\" -- internal/push"},
		{"/work/shop", "n=$(git log --grep push | wc -l); echo $n"},
		{"/work/shop", `git commit -m 'bash -c "$C" is held'`},
		{"/work/shop", `bash run.sh -c "$C"`},
		{"/work/shop", `bash -o pipefail run.sh "$C"`},
		{"/work/shop", `bash -c 'echo "$1"' x "$C"`},
		{"/work/shop", "G=\"$G -v\"; $G ./internal/push"},
		{"/work/shop", "${CC:-gcc} -o push push.c"},
		{"/work/shop", `bash "$SCRIPT" push`},
		{"/work/shop", "git {status,diff}"},
		{"/work/shop", "a=(); git ${a[@]} status"},
		{"/work/shop", "g() { git \"$@\"; }; g commit -m 'push it later'"},
		{"/work/shop", `find . -name x -execdir ls {} \;`},
		{"/work/hq", `find . -name x -execdir ls {} \; ; git push`},
		{"/work/shop", "cat > n.md <<EOF\nG='git push'; $G and xargs git push\nEOF"},
		{"/work/hq", "git commit -m 'SHELLOPTS=physical and GIT_DIR=' && cd /work/hq && git push"},
		{"/work/hq", "git commit -m 'read CDPATH, ${CDPATH:=..}' && cd ../hq && git push"},
		{"/work/hq", "git commit -m 'bash -o pipefail -P -c' && cd /work/hq && git push"},
		{"/work/hq", "cat > n.md <<EOF\nuse sh -P or CDPATH=x\nEOF\ncd /work/hq && git push"},
		{"/work/hq", "unset CDPATH; echo ${CDPATH:-none}; cd ../hq && git push"},
		{"/work/hq", "shopt -s nullglob; git push"},
		{"/work/hq", "bash -o pipefail -c 'cd /work/hq && git push'"},
		{"/work/hq", "bash run.sh -P && cd ../hq && git push"},
		{"/work/hq", "echo origin | xargs git push"},
	} {
		t.Run(c.line, func(t *testing.T) {
			t.Parallel()
			if why := shapesGate(t, c.cwd, c.line); why != "" {
				t.Errorf("%q from %s was held: %q", c.line, c.cwd, why)
			}
		})
	}
}

// A push that would put a roster that does not load on the default branch is
// refused in each way the line may hand it to git or name its repo, and one
// the line does not write out is never taken as the push that repairs a
// roster.
//
// What it costs when this fails: a broken roster reaches the default branch,
// and then the gate holds the push that would fix it.
func TestARosterThatDoesNotLoadIsRefusedInAnyShape(t *testing.T) {
	t.Parallel()
	broken := errors.New("skein.toml:174: summary is 221 characters")
	gate := func(t *testing.T, line string, load error) string {
		t.Helper()
		w := newGuardWorld(t, "builder-2", `{"phase":"building","since":"2026-10-21"}`)
		w.d.Remote = func(context.Context, string) (string, error) { return "acme/hq", nil }
		w.d.Default = func(context.Context, string) (string, error) { return "main", nil }
		w.d.Branch = func(context.Context, string) string { return "main" }
		w.d.PushedRoster = func(_ context.Context, _, dir, src string, _ bool) (bool, error) {
			switch {
			case !strings.Contains(dir, "/fleet"):
				return false, nil
			case src == "bad":
				return true, broken
			}
			return true, nil
		}
		if load != nil {
			w.d.Load = func(string) (*Project, error) { return nil, load }
		}
		return Gate(spec.Event{Kind: EvPreToolUse, Tool: ToolBash, Command: driven(line), Cwd: whole("/work/shop")}, nil, w.d).Deny
	}
	for _, line := range []string{
		"git -C /work/fleet push origin bad:main",
		"$g -C /work/fleet push origin bad:main",
		"cd /work/fleet && $g push origin bad:main",
		"echo x | xargs git -C /work/fleet push origin bad:main",
		"GIT_DIR=/work/fleet/.git; export GIT_DIR; git push origin bad:main",
		"set -a; GIT_DIR=/work/fleet/.git; git push origin bad:main",
		"bash -a -c 'GIT_DIR=/work/fleet/.git; git push origin bad:main'",
		"GIT_DIR=/work/fleet/.git; export GIT_DIR; $g push origin bad:main",
	} {
		if why := gate(t, line, nil); !strings.Contains(why, broken.Error()) {
			t.Errorf("%q: %q, want the loader's words", line, why)
		}
	}
	for _, line := range []string{ // refused for the variable, before the roster is read
		"G='git push'; cd /work/fleet && $G origin bad:main",
		"p=push; git -C /work/fleet $p origin bad:main",
	} {
		if gate(t, line, nil) == "" {
			t.Errorf("%q went through", line)
		}
	}
	unread := errors.New("skein.toml:3: no such key")
	if why := gate(t, "git -C /work/fleet push origin HEAD:main", unread); why != "" {
		t.Errorf("the push that repairs the roster was held: %q", why)
	}
	for _, line := range []string{
		"$g -C /work/fleet push origin HEAD:main",
		"G='git push'; cd /work/fleet && $G origin HEAD:main",
		"GIT_DIR=/work/fleet/.git; export GIT_DIR; git push origin HEAD:main",
		"set -a; GIT_DIR=/work/fleet/.git; git push origin HEAD:main",
		"${GIT:-git} -C /work/fleet push origin HEAD:main",
	} {
		if gate(t, line, unread) == "" {
			t.Errorf("%q went through with the roster unread", line)
		}
	}
}
