package acceptance

// R1 and hard rule 12 (7.7): --dry-run changes nothing. The tests above hold
// it a command at a time; this one holds it over every command that acts,
// found through the binary's own help, so a command added tomorrow is in the
// sweep without anyone listing it.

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

// helpEntry is a command's line under a group of help: its name and
// arguments, then (after two spaces or more) what it does.
var helpEntry = regexp.MustCompile(`^ {4}(\S.*?)(?:\s{2,}.*)?$`)

// subcommands reads a help text's commands: the entries under its groups, each as its usage tokens (name first). The flags and "[command]" are
// not commands.
func subcommands(help string) [][]string {
	var out [][]string
	in := false
	for _, line := range strings.Split(help, "\n") {
		if h := strings.TrimSpace(line); strings.HasPrefix(line, "  ") && !strings.HasPrefix(line, "   ") {
			in = h == "COMMANDS" || h == "THIS COMPUTER" || h == "FOR AGENTS"
			continue
		}
		if !in {
			continue
		}
		// completion prints a shell's script: cobra's own, with no flags of skein's
		if m := helpEntry.FindStringSubmatch(line); m != nil && !strings.HasPrefix(m[1], "completion") {
			out = append(out, strings.Fields(m[1]))
		}
	}
	return out
}

// stand is the value a required argument or flag value gets in the sweep.
func stand(command, placeholder string) string {
	switch p := strings.Trim(placeholder, "[]<>"); {
	case command == "agent add" && p == "name":
		return "newbie"
	case command == "agent remove":
		return "e2e"
	case command == "team update":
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

// thatAct walks the command tree through its help and returns every command
// path that acts, each with the arguments its usage requires (optional ones,
// in [], are left out). No help says which act, since --dry-run is every
// command's: one that acts alone knows --apply until v0.7, and refuses
// --apply=false before it does anything.
func thatAct(t *testing.T, env map[string]string, dir string, path, tokens []string) [][]string {
	t.Helper()
	r := clitest.RunIn(t, dir, env, append(slices.Clone(path), "--help")...)
	var out [][]string
	args := slices.Clone(path)
	if tokens != nil {
		for i := len(path); i < len(tokens); i++ {
			tok := tokens[i]
			switch {
			case tok == "--":
				i = len(tokens)
			case strings.HasPrefix(tok, "[<") && !strings.Contains(tok, "..."):
				args = append(args, stand(strings.Join(path, " "), tok))
			case strings.HasPrefix(tok, "[") || strings.HasSuffix(tok, "]"):
			case strings.HasPrefix(tok, "--") && i+1 < len(tokens) && strings.HasPrefix(tokens[i+1], "<"):
				args = append(args, tok, stand(strings.Join(path, " "), tokens[i+1]))
				i++
			case strings.HasPrefix(tok, "<"):
				args = append(args, stand(strings.Join(path, " "), tok))
			}
		}
		if strings.Join(path, " ") == "agent stop" {
			args = append(args, "builder-2")
		}
		probe := clitest.RunIn(t, dir, env, append(slices.Clone(args), "--apply=false")...)
		if strings.Contains(probe.Out(), "--apply=false is no dry run") {
			out = append(out, args)
		}
	}
	for _, sub := range subcommands(r.Out()) {
		if sub[0] == "claude" || len(path) > 1 { // the hook's events take a payload, not a flag
			continue
		}
		out = append(out, thatAct(t, env, dir, append(slices.Clone(path), sub[0]), append(slices.Clone(path), sub...))...)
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

// A command that acts, run with --dry-run, leaves the project, the home, the
// config and state folders and Claude's folder as they were. The sweep takes
// its commands from the binary's help, so each new one is in it, and fails if
// it finds too few to have walked the tree at all.
//
// What it costs when this fails: a dry run, the thing a person runs to see
// what would happen, has already done it.
func TestEveryCommandThatActsWritesNothingInADryRun(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	home, config, state, data := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	claude := clitest.SignedIn(t, t.TempDir())
	env := map[string]string{
		"HOME": home, "XDG_CONFIG_HOME": config, "XDG_STATE_HOME": state, "XDG_DATA_HOME": data,
		"CLAUDE_CONFIG_DIR": claude,
	}
	run := func(args ...string) clitest.Result { return clitest.RunIn(t, dir, env, args...) }
	if r := run("fleet", "init", "--name", "acme", "--repo", "me/acme", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	for _, args := range [][]string{
		{"agent", "add", "builder-2", "--kind", "builder", "--apply"},
		{"agent", "add", "e2e", "--kind", "e2e", "--reports-to", "builder-2", "--apply"},
	} {
		if r := run(args...); r.Code != 0 {
			t.Fatalf("%v: exit %d:\n%s", args, r.Code, r.Out())
		}
	}

	root := clitest.RunIn(t, dir, env, "--help").Out()
	var cmds [][]string
	for _, sub := range subcommands(root) {
		cmds = append(cmds, thatAct(t, env, dir, sub[:1], sub)...)
	}
	if len(cmds) < 15 {
		t.Fatalf("the sweep found %d commands that act, want 15 or more; its reading of the help is wrong: %v", len(cmds), cmds)
	}
	blank := filepath.Join(t.TempDir(), "tidy") // init writes a roster where there is none, named for its folder
	if err := os.Mkdir(blank, 0o700); err != nil {
		t.Fatal(err)
	}
	roots := []string{dir, blank, home, config, state, data, claude}
	skip := func(string) bool { return false }
	for _, args := range cmds {
		t.Logf("skein %s", strings.Join(args, " "))
		before := snapshot(t, skip, roots...)
		r := clitest.RunIn(t, map[bool]string{true: blank, false: dir}[slices.Equal(args[:min(2, len(args))], []string{"fleet", "init"})], env, append(slices.Clone(args), "--dry-run")...)
		after := snapshot(t, skip, roots...)
		t.Logf("  exit %d", r.Code)
		for p, was := range before {
			if now, ok := after[p]; !ok {
				t.Errorf("skein %s (exit %d) removed %s", strings.Join(args, " "), r.Code, p)
			} else if now != was {
				t.Errorf("skein %s (exit %d) changed %s in a dry run", strings.Join(args, " "), r.Code, p)
			}
		}
		for p := range after {
			if _, ok := before[p]; !ok {
				t.Errorf("skein %s (exit %d) wrote %s in a dry run", strings.Join(args, " "), r.Code, p)
			}
		}
	}
}
