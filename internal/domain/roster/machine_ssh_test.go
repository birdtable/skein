package roster_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/formation"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// sshRoster is a roster of one builder whose launcher line is launcher and
// whose end is more: the roster's side of the rule.
func sshRoster(launcher, more string) []byte {
	return []byte(`project  = "acme"
skein    = "0.1"
launcher = "` + launcher + `"
cap      = 2

[agents]
builder-2 = { kind = "builder", repo = "acme/shop" }
` + more)
}

// machineHome is the words every refusal ends with: where the ssh
// launcher is chosen, and by whom.
const machineHome = `"ssh" is the machine's to choose, never a roster's: its owner sets [launcher] kind = "ssh" and host in machine.toml`

// The ssh launcher is opt-in by the machine's owner, never a default and
// never a roster someone else wrote (the operator, 6 Dec, #188): machine.toml's
// [launcher] kind = "ssh" with a host reads, its keys are in the locked
// class, so a misspelling is refused with the key it meant, and a roster, a
// kind's file or an agent's that names ssh or an ssh host is refused naming
// the key and machine.toml.
//
// What it costs when this fails: a roster pulled from someone else's repo
// sends this machine's agents over ssh to a host its owner never chose, or
// a typo in machine.toml leaves the launcher on a default nobody wrote.
func TestSSHIsChosenByTheMachineOnly(t *testing.T) {
	t.Parallel()
	t.Run("machine.toml chooses ssh and its host", func(t *testing.T) {
		t.Parallel()
		c, err := formation.ParseMachine("machine.toml", []byte("[launcher]\nkind = \"ssh\"\nhost = \"box\"\n"))
		if err != nil {
			t.Fatal(err)
		}
		if host, ok := c.Launcher.SSH(); !ok || host != "box" {
			t.Errorf("SSH() = %q, %v, want box, true", host, ok)
		}
		if c, err := formation.ParseMachine("machine.toml", nil); err != nil {
			t.Fatal(err)
		} else if _, ok := c.Launcher.SSH(); ok {
			t.Error("a machine.toml with no [launcher] chose ssh: it is never a default")
		}
	})
	t.Run("machine.toml's [launcher] is locked", func(t *testing.T) {
		t.Parallel()
		for _, c := range []struct{ name, toml, want string }{
			{"a misspelled key is refused with the one it meant", "[launcher]\nkind = \"ssh\"\nhots = \"box\"\n",
				"machine.toml:3: launcher.hots is not a key skein knows (expected a key of [launcher]). Did you mean host?"},
			{"a kind that is no launcher", "[launcher]\nkind = \"tmx\"\n",
				`launcher.kind "tmx" is not one of tmux, superset, orca, claude, ssh`},
			{"a host beside this machine's own launcher", "[launcher]\nkind = \"tmux\"\nhost = \"box\"\n",
				"launcher.host is the ssh launcher's: tmux runs on this machine"},
			{"a host with no kind", "[launcher]\nhost = \"box\"\n",
				"launcher.kind is not set: a host is the ssh launcher's"},
			{"ssh with no host", "[launcher]\nkind = \"ssh\"\n",
				"launcher.host is not set: the ssh launcher needs the host it reaches"},
			{"a host ssh reads as an option", "[launcher]\nkind = \"ssh\"\nhost = \"-oProxyCommand=x\"\n",
				`launcher.host "-oProxyCommand=x" is not a host: it begins with a dash or holds a space`},
		} {
			if _, err := formation.ParseMachine("machine.toml", []byte(c.toml)); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("%s: err = %v, want refused with %q", c.name, err, c.want)
			}
		}
	})
	t.Run("a roster naming ssh or an ssh host is refused", func(t *testing.T) {
		t.Parallel()
		if _, err := formation.Parse("skein.toml", sshRoster("tmux", "")); err != nil {
			t.Fatalf("the roster without ssh: %v", err)
		}
		for _, c := range []struct {
			name string
			toml []byte
			want string
		}{
			{"launcher = \"ssh\"", sshRoster("ssh", ""), "skein.toml:3: launcher " + machineHome},
			{"machine.toml's [launcher] written in the roster", sshRoster("tmux", "\n[launcher]\nkind = \"ssh\"\nhost = \"box\"\n"),
				"skein.toml:9: [launcher] is a table of machine.toml's: " + machineHome},
		} {
			if _, err := formation.Parse("skein.toml", c.toml); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("%s: err = %v, want refused with %q", c.name, err, c.want)
			}
		}
	})
	t.Run("a kind's or an agent's file naming ssh is refused", func(t *testing.T) {
		t.Parallel()
		if why := roster.CheckSetting("launcher", "tmux"); why != "" {
			t.Errorf("launcher tmux in an agent's file: %s", why)
		}
		if why := roster.CheckSetting("launcher", "ssh"); !strings.HasPrefix(why, machineHome) {
			t.Errorf("launcher ssh in an agent's file: %q, want %q", why, machineHome)
		}
		for _, c := range []struct{ name, file, want string }{
			{"a kind's launcher = \"ssh\"", "launcher = \"ssh\"\n", "kinds/builder.toml:1: launcher " + machineHome},
			{"machine.toml's [launcher] written in a kind's file", "[launcher]\nkind = \"ssh\"\nhost = \"box\"\n",
				"launcher is a table of machine.toml's: " + machineHome},
		} {
			repo := isolate.TempDir(t)
			for name, body := range map[string]string{"skein.toml": string(sshRoster("tmux", "")), "kinds/builder.toml": c.file} {
				if err := os.MkdirAll(filepath.Dir(filepath.Join(repo, name)), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(repo, name), []byte(body), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := rostertree.Load(rostertree.Paths{Roster: filepath.Join(repo, "skein.toml")}); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("%s: err = %v, want refused with %q", c.name, err, c.want)
			}
		}
	})
}
