package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// legacyTree is formation's single-file example, with the cards it names,
// in a roster repo of its own.
func legacyTree(t *testing.T) (string, *Tree) {
	t.Helper()
	dir := t.TempDir()
	b, err := os.ReadFile("../formation/testdata/acme.toml")
	if err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(dir, "skein.toml"), string(b))
	for _, card := range []string{"orchestrator", "lead", "builder", "reviewer", "scout"} {
		put(t, filepath.Join(dir, "roles", card+".md"), "the "+card+"'s card\n")
	}
	tr, err := Load(Paths{Roster: filepath.Join(dir, "skein.toml")})
	if err != nil {
		t.Fatal(err)
	}
	return dir, tr
}

func put(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// The single-file roster keeps working, and check --suggest's split of it
// gives every agent and every kind the same effective config, hash for
// hash, from short files and no [[agent]] block.
//
// What it costs when this fails: following the suggestion changes what the
// project runs, which is the one thing a migration must not do.
func TestTheSuggestedSplitChangesNoAgentsConfig(t *testing.T) {
	_, old := legacyTree(t)
	sp, ok := old.Suggest()
	if !ok {
		t.Fatal("nothing suggested for a single-file roster")
	}
	dir := t.TempDir()
	for _, f := range sp.Files {
		if n := keyCount([]byte(f.Content)); n > 25 {
			t.Errorf("%s is %d lines of keys:\n%s", f.Path, n, f.Content)
		}
		if strings.Contains(f.Content, "[[agent]]") {
			t.Errorf("%s still has an [[agent]] block", f.Path)
		}
		put(t, filepath.Join(dir, f.Path), f.Content)
	}
	for _, m := range sp.Moves {
		b, err := os.ReadFile(filepath.Join(old.Dir(), m.From))
		if err != nil {
			t.Fatal(err)
		}
		put(t, filepath.Join(dir, m.To), string(b))
	}
	split, err := Load(Paths{Roster: filepath.Join(dir, "skein.toml")})
	if err != nil {
		t.Fatalf("the suggestion does not load: %v", err)
	}
	names := old.Agents()
	for _, k := range old.Kinds() {
		if !old.kinds[k].builtin {
			names = append(names, k)
		}
	}
	for _, name := range names {
		was, now := resolve(t, old, name), resolve(t, split, name)
		if was.Hash != now.Hash {
			t.Errorf("%s: %s became %s: %+v", name, was.Hash, now.Hash, Diff(was, now))
		}
	}
	if _, ok := split.Suggest(); ok {
		t.Error("the split tree is offered a split again")
	}
	if hasWarning(split, "[[agent]] blocks") {
		t.Errorf("the split tree still warns: %v", split.Warnings())
	}
}

// What every agent of a kind sets alike goes to the kind, what differs stays
// with the agent, and a card the agents share becomes the kind's Markdown.
func TestTheSplitPutsEachValueWhereItBelongs(t *testing.T) {
	tr := mustTree(t, map[string]string{"skein.toml": "project = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 2\n" +
		"[[agent]]\nname = \"builder-2\"\nrole = \"builder\"\nrepo = \"acme/shop\"\nworktree = \"builder-2\"\ncard = \"roles/b.md\"\nmodel = \"sonnet\"\ncontext = 200_000\n" +
		"[[agent]]\nname = \"builder-3\"\nrole = \"builder\"\nrepo = \"acme/shop\"\nworktree = \"b3\"\ncard = \"roles/b.md\"\nmodel = \"sonnet\"\ntools = [\"Read\"]\n",
		"roles/b.md": "card\n"})
	sp, _ := tr.Suggest()
	got := map[string]string{}
	for _, f := range sp.Files {
		got[f.Path] = f.Content
	}
	if got["kinds/builder.toml"] != "model = \"sonnet\"\n" {
		t.Errorf("kinds/builder.toml:\n%s", got["kinds/builder.toml"])
	}
	if got["agents/builder-2.toml"] != "context = 200_000\n" || got["agents/builder-3.toml"] != "allow = [\"Read\"]\n" {
		t.Errorf("agents: %q %q", got["agents/builder-2.toml"], got["agents/builder-3.toml"])
	}
	if !strings.Contains(got["skein.toml"], `builder-3 = { kind = "builder", repo = "acme/shop", worktree = "b3" }`) {
		t.Errorf("skein.toml:\n%s", got["skein.toml"])
	}
	if len(sp.Moves) != 1 || sp.Moves[0] != (Move{From: "roles/b.md", To: "kinds/builder.md"}) {
		t.Errorf("moves: %+v", sp.Moves)
	}
}

// The split keeps a team's runs in the team's table, so following it reads
// the same run logs.
func TestTheSplitKeepsATeamsRunLogs(t *testing.T) {
	dir := t.TempDir()
	put(t, filepath.Join(dir, "skein.toml"), "project = \"acme\"\nskein = \"0.1\"\nlauncher = \"tmux\"\ncap = 2\n"+
		"[teams.shop]\nshare = 0.5\nlead = \"shop-lead\"\nruns = { repo = \"acme/shop\", dir = \"logs\" }\n"+
		"[[agent]]\nname = \"shop-lead\"\nrole = \"lead\"\nteam = \"shop\"\nrepo = \"acme/shop\"\nworktree = \"shop-lead\"\nmodel = \"opus\"\n"+
		"[[agent]]\nname = \"builder-2\"\nrole = \"builder\"\nteam = \"shop\"\nreports_to = \"shop-lead\"\nrepo = \"acme/shop\"\nworktree = \"builder-2\"\nmodel = \"sonnet\"\n")
	tr, err := Load(Paths{Roster: filepath.Join(dir, "skein.toml")})
	if err != nil {
		t.Fatal(err)
	}
	sp, ok := tr.Suggest()
	if !ok {
		t.Fatal("nothing suggested")
	}
	out := t.TempDir()
	for _, f := range sp.Files {
		put(t, filepath.Join(out, f.Path), f.Content)
	}
	split, err := Load(Paths{Roster: filepath.Join(out, "skein.toml")})
	if err != nil {
		t.Fatalf("the suggestion does not load: %v", err)
	}
	if r, at, ok := split.Formation.RunsFor("shop"); !ok || r.Repo != "acme/shop" || r.Folder() != "logs" || at != "[teams.shop] runs" {
		t.Errorf("%+v %s %v", r, at, ok)
	}
}
