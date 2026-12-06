package repo

// #4425: the opt-in ssh launcher's trust, as the operator ruled it on
// 6 Dec (#188), is stated where a person reads it before trusting skein:
// SECURITY.md says what skein does with ssh and what it never does, the
// README names it and points there.

import (
	"maps"
	"strings"
	"testing"
)

// sshTrust are the facts SECURITY.md states about the ssh launcher, each a
// phrase its paragraph holds.
var sshTrust = []string{ //nolint:gochecknoglobals // a table the test and its planted case read
	"## The ssh launcher",
	"never listens on a network and holds no credential",
	"`BatchMode=yes`",
	"by its argv, never through a shell",
	"as the person running skein",
	"own\nkeys, ssh agent and `known_hosts`",
	"machine.toml's `[launcher]`",
	"never a default",
	"No start runs\nover ssh.",
}

// sshFaults is what the docs in files leave out of the ssh launcher's trust.
func sshFaults(files map[string][]byte) []string {
	var out []string
	sec := string(files["SECURITY.md"])
	for _, p := range sshTrust {
		if !strings.Contains(sec, p) {
			out = append(out, "SECURITY.md does not say "+strings.ReplaceAll(p, "\n", " "))
		}
	}
	if r := string(files["README.md"]); !strings.Contains(r, "**The ssh launcher, opt-in.**") || !strings.Contains(r, "[SECURITY.md](SECURITY.md) says what you\n  trust with it") {
		out = append(out, "README.md does not name the ssh launcher and point at SECURITY.md")
	}
	return out
}

// SECURITY.md names the ssh launcher and what a person trusts with it: skein
// never listens and holds no credential, runs the system ssh by argv in
// batch mode as the person, to the host machine.toml names, with the
// person's own keys and known_hosts, never as a default, and that no start
// runs over ssh. The README names it and points there. A SECURITY.md without the paragraph is found.
//
// What it costs when this fails: a person turns on the ssh launcher without
// knowing it runs as them with their keys.
func TestSecurityNamesTheSSHLauncher(t *testing.T) {
	t.Parallel()
	files := map[string][]byte{}
	for _, p := range []string{"SECURITY.md", "README.md"} {
		f, ok := repoTree(t)[p]
		if !ok {
			t.Fatalf("%s is not in the tree", p)
		}
		files[p] = f.Data
	}
	for _, f := range sshFaults(files) {
		t.Error(f)
	}
	cut := maps.Clone(files)
	sec := string(files["SECURITY.md"])
	if before, _, ok := strings.Cut(sec, "## The ssh launcher"); ok {
		cut["SECURITY.md"] = []byte(before)
	}
	if len(sshFaults(cut)) < len(sshTrust) {
		t.Errorf("a SECURITY.md without the ssh launcher's paragraph was found as %q", sshFaults(cut))
	}
}
