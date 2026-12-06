package acceptance

// R1 and hard rule 12 (7.7): nothing changes without --apply. The tests above
// hold it a command at a time; this one holds it over every command that
// declares the flag, found in the binary's own help, so a command added
// tomorrow is in the sweep without anyone listing it.

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/clitest"
)

var (
	// helpEntry is a command's line under COMMANDS or MORE in help: its
	// name and arguments, then (after two spaces or more) what it does.
	helpEntry = regexp.MustCompile(`^ {4}(\S.*?)(?:\s{2,}.*)?$`)
	// applyFlag is --apply declared under FLAGS, and not named in prose.
	applyFlag = regexp.MustCompile(`(?m)^\s+--apply(\s|$)`)
)

// subcommands reads a help text's commands: the entries under COMMANDS and
// MORE, each as its usage tokens (name first). The flags and "[command]" are
// not commands.
func subcommands(help string) [][]string {
	var out [][]string
	in := false
	for _, line := range strings.Split(help, "\n") {
		if h := strings.TrimSpace(line); strings.HasPrefix(line, "  ") && !strings.HasPrefix(line, "   ") {
			in = h == "COMMANDS" || h == "MORE"
			continue
		}
		if !in {
			continue
		}
		if m := helpEntry.FindStringSubmatch(line); m != nil {
			out = append(out, strings.Fields(m[1]))
		}
	}
	return out
}

// stand is the value a required argument or flag value gets in the sweep.
func stand(command, placeholder string) string {
	switch p := strings.Trim(placeholder, "[]<>"); {
	case command == "add" && p == "name":
		return "newbie"
	case command == "remove":
		return "e2e"
	case command == "team":
		return "crew"
	case p == "text":
		return "hello"
	case strings.Contains(p, "new-name"):
		return "fixer-1"
	case strings.Contains(p, "session"):
		return "0c3e1d52-aaaa-bbbb-cccc-000000000001"
	case strings.Contains(p, "skein.toml"):
		return "skein.toml"
	case p == "kind":
		return "builder"
	case p == "agent", p == "name", strings.Contains(p, "agent|"):
		return "builder-2"
	}
	return "x"
}

// withApply walks the command tree through its help and returns every
// command path that declares --apply, each with the arguments its usage
// requires (optional ones, in [], are left out).
func withApply(t *testing.T, env map[string]string, dir string, path, tokens []string) [][]string {
	t.Helper()
	r := clitest.RunIn(t, dir, env, append(slices.Clone(path), "--help")...)
	var out [][]string
	if applyFlag.MatchString(r.Out()) {
		args := slices.Clone(path)
		for i := 1; i < len(tokens); i++ {
			tok := tokens[i]
			switch {
			case tok == "--":
				i = len(tokens)
			case strings.HasPrefix(tok, "[<") && !strings.Contains(tok, "..."):
				args = append(args, stand(tokens[0], tok))
			case strings.HasPrefix(tok, "[") || strings.HasSuffix(tok, "]"):
			case strings.HasPrefix(tok, "--") && i+1 < len(tokens) && strings.HasPrefix(tokens[i+1], "<"):
				args = append(args, tok, stand(tokens[0], tokens[i+1]))
				i++
			case strings.HasPrefix(tok, "<"):
				args = append(args, stand(tokens[0], tok))
			}
		}
		if tokens[0] == "stop" {
			args = append(args, "--all")
		}
		out = append(out, args)
	}
	for _, sub := range subcommands(r.Out()) {
		if sub[0] == "claude" || len(path) > 2 { // the hook's events take a payload, not a flag
			continue
		}
		out = append(out, withApply(t, env, dir, append(slices.Clone(path), sub[0]), append(slices.Clone(path), sub...))...)
	}
	return out
}

// snapshot is every file under roots, by path, with its mode and a digest of
// its content, and every folder with its mode: a dry run that makes an empty
// folder has written something.
func snapshot(t *testing.T, skip func(string) bool, roots ...string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, root := range roots {
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if skip(p) {
				return nil
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			if d.IsDir() {
				out[p] = "dir " + info.Mode().String()
				return nil
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			sum := sha256.Sum256(b)
			out[p] = info.Mode().String() + " " + hex.EncodeToString(sum[:])
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return out
}

// A command that declares --apply and runs without it leaves the project, the
// home, the config and state folders and Claude's folder as they were. The
// sweep takes its commands from the binary's help, so each new one is in it,
// and fails if it finds too few to have walked the tree at all.
//
// What it costs when this fails: a dry run, the thing a person runs to see
// what would happen, changes it, and R1's plan-then-apply is a plan that has
// already been applied.
func TestEveryCommandWithApplyWritesNothingWithoutIt(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	home, config, state, data := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	claude := clitest.SignedIn(t, t.TempDir())
	env := map[string]string{
		"HOME": home, "XDG_CONFIG_HOME": config, "XDG_STATE_HOME": state, "XDG_DATA_HOME": data,
		"CLAUDE_CONFIG_DIR": claude,
	}
	run := func(args ...string) clitest.Result { return clitest.RunIn(t, dir, env, args...) }
	if r := run("init", "--project", "acme", "--repo", "me/acme", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	for _, args := range [][]string{
		{"add", "builder-2", "--kind", "builder", "--apply"},
		{"add", "e2e", "--kind", "e2e", "--reports-to", "builder-2", "--apply"},
	} {
		if r := run(args...); r.Code != 0 {
			t.Fatalf("%v: exit %d:\n%s", args, r.Code, r.Out())
		}
	}

	root := clitest.RunIn(t, dir, env, "--help").Out()
	var cmds [][]string
	for _, sub := range subcommands(root) {
		cmds = append(cmds, withApply(t, env, dir, sub[:1], sub)...)
	}
	if len(cmds) < 15 {
		t.Fatalf("the sweep found %d commands with --apply, want 15 or more; its reading of the help is wrong: %v", len(cmds), cmds)
	}
	blank := filepath.Join(t.TempDir(), "tidy") // init writes a roster where there is none, named for its folder
	if err := os.Mkdir(blank, 0o700); err != nil {
		t.Fatal(err)
	}
	roots := []string{dir, blank, home, config, state, data, claude}
	// The index is a cache derived from what the runtime wrote and every
	// reader opens it, doctor included, so its folder, and the skein folder
	// that holds it, are not what a dry run may leave alone. Anything else
	// under the state folder still counts.
	index := filepath.Join(state, "skein", "index")
	skip := func(p string) bool {
		return p == filepath.Join(state, "skein") || p == index || strings.HasPrefix(p, index+string(filepath.Separator))
	}
	for _, args := range cmds {
		t.Logf("skein %s", strings.Join(args, " "))
		before := snapshot(t, skip, roots...)
		r := clitest.RunIn(t, map[bool]string{true: blank, false: dir}[args[0] == "init"], env, args...)
		after := snapshot(t, skip, roots...)
		t.Logf("  exit %d", r.Code)
		for p, was := range before {
			if now, ok := after[p]; !ok {
				t.Errorf("skein %s (exit %d) removed %s", strings.Join(args, " "), r.Code, p)
			} else if now != was {
				t.Errorf("skein %s (exit %d) changed %s without --apply", strings.Join(args, " "), r.Code, p)
			}
		}
		for p := range after {
			if _, ok := before[p]; !ok {
				t.Errorf("skein %s (exit %d) wrote %s without --apply", strings.Join(args, " "), r.Code, p)
			}
		}
	}
}
