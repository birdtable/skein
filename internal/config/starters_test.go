package config

import (
	"strings"
	"testing"
)

// solo is the smallest project: one file, one line for its one agent, of a
// starter kind, with no kinds/ or agents/ folder and no machine.toml.
const solo = `project  = "tidy"
skein    = "0.1"
launcher = "tmux"
cap      = 1

[agents]
builder = { kind = "builder", repo = "me/tidy" }
`

// A project of one agent is one short file: the starter kind gives its
// settings, nothing warns, and config show says where each came from.
//
// What it costs when this fails: a small project has to grow folders it
// doesn't need, or check nags it to split one file.
func TestASmallProjectIsOneShortFile(t *testing.T) {
	if n := keyCount([]byte(solo)); n > 8 {
		t.Fatalf("the smallest roster is %d lines", n)
	}
	tr := mustTree(t, map[string]string{"skein.toml": solo})
	if w := tr.Warnings(); len(w) > 0 {
		t.Errorf("a one-agent project is warned: %v", w)
	}
	e := resolve(t, tr, "builder")
	if e.Context != 300_000 || e.Mode != "acceptEdits" || e.MCP == nil || len(e.MCP) != 0 {
		t.Errorf("the starter builder: %+v", e)
	}
	if got := e.Sources["context"][0].String(); got != "skein's starter builder:3" {
		t.Errorf("context came from %s", got)
	}
}

// A kinds/<kind>.toml replaces a starter whole, a kinds/<kind>.md beside a
// starter only adds its card, and an [[agent]] block's role never takes a
// starter's values, so no roster written before the starters changes.
func TestAStarterIsReplacedWholeAndNeverReachesABlock(t *testing.T) {
	tr := mustTree(t, map[string]string{"skein.toml": solo, "kinds/builder.toml": "model = \"opus\"\n"})
	if e := resolve(t, tr, "builder"); e.Model != "opus" || e.Context != 0 || e.Mode != "" {
		t.Errorf("replaced: %+v", e)
	}
	tr = mustTree(t, map[string]string{"skein.toml": solo, "kinds/builder.md": "card\n"})
	if e := resolve(t, tr, "builder"); e.Context != 300_000 || len(e.Instructions) != 1 {
		t.Errorf("a card beside a starter: %+v", e)
	}
	block := "project = \"tidy\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 1\n[[agent]]\nname = \"b\"\nrole = \"builder\"\nrepo = \"me/tidy\"\nworktree = \"b\"\n"
	if e := resolve(t, mustTree(t, map[string]string{"skein.toml": block}), "b"); e.Context != 0 || e.Mode != "" {
		t.Errorf("a block's role took the starter: %+v", e)
	}
}

// The file add writes for a kind is the starter's own when the kind is one,
// and a blank template listing the keys when it is not.
//
// What it costs when this fails: add writes a starter kind as an empty file,
// or a new kind with no keys to start from.
func TestAddWritesAKindsKeysOrItsStarter(t *testing.T) {
	t.Parallel()
	if b, ok := Starter("builder"); !ok || string(KindTemplate("builder")) != string(b) {
		t.Error("add does not write the starter's own file for a starter kind")
	}
	if !strings.Contains(string(KindTemplate("designer")), "# model =") {
		t.Error("the blank template lists no keys")
	}
	if _, ok := Starter("orchestrator"); ok {
		t.Error("a starter nobody wrote")
	}
}
