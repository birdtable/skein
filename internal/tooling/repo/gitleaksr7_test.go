package repo

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// gitleaks is the pinned gitleaks: gitleaks-bin's copy in .tools/bin when it
// is tools/gitleaks.mod's version, or else one installed for this run.
func gitleaks(t *testing.T) string {
	t.Helper()
	pin := toolPin(t, root(t), "gitleaks", "github.com/zricethezav/gitleaks/v8")
	if pin == "" {
		t.Fatal("tools/gitleaks.mod pins no gitleaks")
	}
	own := filepath.Join(root(t), ".tools", "bin", "gitleaks")
	if _, err := os.Stat(own); err == nil {
		if out, code := isolate.Exec(t, "", hostFreeEnv(), "", own, "version"); code == 0 && strings.TrimSpace(out) == pin {
			return own
		}
	}
	return isolate.Tool(t, "gitleaks", "github.com/zricethezav/gitleaks/v8@v"+pin)
}

// R7's rules that need no list are .gitleaks.toml's: a home folder by
// its user's name, a tailnet's name and a home or tailnet address. Each is
// planted in a file of its own and scanned with the repo's own config, so
// gitleaks' keyword prefilter runs as task secrets-history runs it: the home rule's
// \p{L}\p{N} finds a name in another script under the keywords home and users.
// The stand-ins pass. A ~ splits each planted value, so this file, which
// task secrets-history scans too, holds none of them.
//
// What it costs when this fails: a path, a tailnet or an address of somebody's
// reaches the tree, and nothing that runs on a push says so.
func TestGitleaksFindsAHomeATailnetAndAnAddress(t *testing.T) {
	t.Parallel()
	caught := map[string]struct{ line, rule, secret string }{
		"home.md":            {"cd /ho~me/zzhost/agents", "home-folder-by-name", "zzhost"},
		"users.md":           {"open /Us~ers/zzhost/Code", "home-folder-by-name", "zzhost"},
		"windows.md":         {`C:\Us~ers\zzhost\skein`, "home-folder-by-name", "zzhost"},
		"drive.md":           {"/mnt/c/Us~ers/zzhost", "home-folder-by-name", "zzhost"},
		"dot.md":             {"/ho~me/./zzhost", "home-folder-by-name", "zzhost"},
		"json.md":            {`{"dir": "\/ho~me\/zzhost"}`, "home-folder-by-name", "zzhost"},
		"script.md":          {"/Us~ers/Ζωή/notes", "home-folder-by-name", "Ζωή"},
		"person.go":          {`dir := "/Us~ers/zzperson/x"`, "home-folder-by-name", "zzperson"},
		"cwd.md":             {"cwd: /ho~me/zzperson/acme", "home-folder-by-name", "zzperson"},
		"old-alex.md":        {"cd /ho~me/a~lex/agents", "home-folder-by-name", "a~lex"},
		"old-ann.md":         {"cd /ho~me/a~nn/agents", "home-folder-by-name", "a~nn"},
		"old-dev.md":         {"cd /ho~me/d~ev/agents", "home-folder-by-name", "d~ev"},
		"old-ops.md":         {"cd /ho~me/o~ps/agents", "home-folder-by-name", "o~ps"},
		"old-box.md":         {"cd /ho~me/b~ox/agents", "home-folder-by-name", "b~ox"},
		"old-acme.md":        {"cd /ho~me/a~cme/agents", "home-folder-by-name", "a~cme"},
		"old-claude-team.md": {"cd /ho~me/c~laude-team/agents", "home-folder-by-name", "c~laude-team"},
		"old-a.md":           {"cd /ho~me/a~/agents", "home-folder-by-name", "a~"},
		"upper.md":           {"cd /ho~me/S~omeone/agents", "home-folder-by-name", "S~omeone"},
		"hidden.md":          {"cd /ho~me/.zzhost/agents", "home-folder-by-name", ".zzhost"},
		"tailnet.md":         {"ssh box.zz-net.ts~.net", "tailnet-name", "zz-net"},
		"router.md":          {"the router is 192.168~.1.1", "home-address-ipv4", "192.168~.1.1"},
		"ten.md":             {"10.0~.0.5:8080", "home-address-ipv4", "10.0~.0.5"},
		"docker.md":          {"172.20~.1.2", "home-address-ipv4", "172.20~.1.2"},
		"cgnat.md":           {"100.101~.102.103", "home-address-ipv4", "100.101~.102.103"},
		"ula.md":             {"fd12:~3456:789a::1", "home-address-ipv6", "fd12:~3456:789a::1"},
		"tailscale.md":       {"fd7a:~115c:a1e0::5", "home-address-ipv6", "fd7a:~115c:a1e0::5"},
		"mac.md":             {"ether 00:1b:~21:3c:4d:5e", "home-address-mac", "00:1b:~21:3c:4d:5e"},
	}
	passed := map[string]string{
		"someone.md":   "/home/someone/agents and /Users/me/Code",
		"you.md":       "/home/you/agents, /home/user, /Users/you/Code, /Us~ers/<na~me>/x and /Us~ers/...",
		"four.md":      "/ho~me/test, /ho~me/x, /Us~ers/<us~er>/x and C:\\Us~ers\\someone",
		"var.md":       "/var/home/zzhost and $HOME/.claude and /home/$USER",
		"homes.md":     "/home/someone/x, /home/me, /Us~ers/x/src, /acme/home/agents/hub, trial/home/agents",
		"stand-in.md":  "box.example-tailnet.ts.net and example-tailnet.ts.net",
		"docs-v4.md":   "192.0.2.1, 198.51.100.7 and 203.0.113.9",
		"docs-v6.md":   "2001:db8::1, fd00:db8::1 and fd7a:115c:a1e0::1",
		"versions.md":  "go 1.27.1, v0.10.1, 1.2.3.4.5 and 100.0",
		"local-mac.md": "02:42:ac:11:00:02 and 00:00:00:00:00:00",
	}
	dir := t.TempDir()
	for f, c := range caught {
		if err := os.WriteFile(filepath.Join(dir, f), []byte(plant(c.line)+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for f, line := range passed {
		if err := os.WriteFile(filepath.Join(dir, f), []byte(plant(line)+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	report := filepath.Join(t.TempDir(), "report.json")
	if out, code := isolate.Exec(t, "", hostFreeEnv(), "", gitleaks(t), "dir", "--no-banner", "--exit-code", "0",
		"--config", filepath.Join(root(t), ".gitleaks.toml"), "--report-format", "json", "--report-path", report, dir); code != 0 {
		t.Fatalf("gitleaks dir: exit %d\n%s", code, out)
	}
	b, err := os.ReadFile(report)
	if err != nil {
		t.Fatal(err)
	}
	var findings []struct{ RuleID, File, Secret string }
	if err := json.Unmarshal(b, &findings); err != nil {
		t.Fatal(err)
	}
	got := map[string][]string{}
	for _, f := range findings {
		got[filepath.Base(f.File)] = append(got[filepath.Base(f.File)], f.RuleID+" "+f.Secret)
	}
	for f, c := range caught {
		// the home rule's secret may begin with the separator before the name
		if !slices.ContainsFunc(got[f], func(g string) bool {
			return strings.HasPrefix(g, c.rule+" ") && strings.HasSuffix(g, plant(c.secret))
		}) {
			t.Errorf("%s: %q was let through: want %s %s, found %v", f, plant(c.line), c.rule, plant(c.secret), got[f])
		}
	}
	for f, line := range passed {
		if len(got[f]) != 0 {
			t.Errorf("%s: %q was refused: %v", f, plant(line), got[f])
		}
	}
}
