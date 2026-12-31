package repo

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/words"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// runJSONDoc is docs/exit-codes.md's section on a command whose --json is
// its run.
const runJSONDoc = "\n" +
	"## Any other command in `--json`\n" +
	"\n" +
	"A command that answers in a shape of its own, such as `status` or `plan`, keeps it. The\n" +
	"rest, which change something or answer in lines, end on one object that says how the run\n" +
	"went. The person's lines go to stderr as well, and the exit code is the text form's.\n" +
	"\n" +
	"    {\"fleet\": \"\", \"dry_run\": true,\n" +
	"     \"changes\": [\"write skein.toml\"], \"lines\": [\"write skein.toml\"],\n" +
	"     \"error\": null, \"reason\": null, \"retry\": null,\n" +
	"     \"ending\": {\"word\": \"done\", \"code\": 0}}\n" +
	"\n" +
	"`agent add`, `import`, `remove` and `rename`, and `assign`, change one agent, and theirs has\n" +
	"`agents` too, after `fleet`: that agent's entry, as an agent's verb has it. A rename's is by\n" +
	"the old name, an import's by the name `--as` gives. A line skein can't read has none.\n" +
	"\n" +
	"    \"agents\": [{\"name\": \"builder-2\", \"result\": \"added\", \"reason\": null, \"retry\": null}]\n" +
	"\n" +
	"`changes` is each change made, or in a dry run the ones it would make. `lines` is\n" +
	"what a person reads on stdout, line by line. `error` is the failure's words. `fleet` is\n" +
	"empty where the command does not say its fleet. `hook`, `completion`,\n" +
	"`help`, `skein log` alone and `skein` alone have no answer to `--json`, and refuse it.\n" +
	"A line skein can't read, or flags that say two things, such as `--json` with `--plain`,\n" +
	"end on usage: the object then has no changes, no lines and the reason `usage`.\n"

// exitDoc is docs/exit-codes.md as skein's table of endings writes it: the
// table, then what became of the old codes.
func exitDoc() string {
	var b strings.Builder
	b.WriteString(`# Exit codes

<!-- Written from internal/kernel/ending by TestExitCodesDocumented, which fails
while the two differ. SKEIN_GOLDEN=write go test ./internal/tooling/repo
-run '^TestExitCodesDocumented$' writes it again. -->

Every skein command ends on one kind of skein's table (` + "`internal/kernel/ending`" + `,
checked by go-run/exit): a closing word a person reads and a code a script
branches on. The code says what a script can do next, and the word tells
apart the kinds that share one. ` + "`skein --help`" + ` ends on the same codes, on one
line.

| Code | Word | Meaning |
|---|---|---|
`)
	for _, k := range ending.Ends() {
		fmt.Fprintf(&b, "| %d | %s | %s |\n", k.Code, k.Word, ending.Meaning(k.Name))
	}
	fmt.Fprintf(&b, "\nThe table also holds %s, at code %d, because go-console's session needs\nthe kind. No skein command ends on it.\n",
		ending.Declined, ending.Code(ending.Declined))
	b.WriteString(`
## A failure's last line

A run that fails ends on one more line, last, on stderr, so a ` + "`--json`" + ` run's stdout
stays its objects: why, in a token a script matches, and whether running the
same command again can help. A start that queued says it too, though it exits 0.

    reason: <token> · retry: safe|no|after N s

A command whose exit code is another program's (` + "`skein job`" + `'s
command, the forge program, the hook) passes it on with no line. A tool call the
hook refuses for want of the Engine's answer says the line in its refusal.

| Token | Retry | Meaning |
|---|---|---|
`)
	said := words.Tokens()
	for _, t := range slices.Sorted(maps.Keys(said)) {
		fmt.Fprintf(&b, "| %s | %s | %s |\n", t, said[t].Retry, said[t].Meaning)
	}
	b.WriteString("\n`--apply`, which is gone, ends on `renamed`, exit 2, and its line says what to type. A command that\nasks before it acts ends on `needs_yes`, exit 2, where nobody can answer, and names the line with\n`--yes`.\n")
	b.WriteString(`
## An agent's verb in ` + "`--json`" + `

` + "`fleet start`, `fleet stop`, and `agent start`, `run`, `stop`, `pause`, `send` and `diff`" + ` with ` + "`--json`" + `
answer once the run ends, with one object on stdout. The person's lines and the reason
line go to stderr, and the exit code is the text form's. A dry run says ` + "`planned`" + ` for
an agent it would act on, and one of ` + "`fleet start` or `agent start`" + ` has the whole plan, each
check among it, under ` + "`plan`" + `. ` + "`agent diff`" + ` says ` + "`same` or `differs`" + `, with each change under ` + "`diff`" + `.

    {"fleet": "acme",
     "agents": [{"name": "hub", "result": "started", "reason": null, "retry": null}],
     "reason": null, "retry": null,
     "ending": {"word": "done", "code": 0}}

A line skein can't read, ending on usage, answers with no agents.

An agent has one entry. Its result is one of: ` + strings.Join(ui.Results(), ", ") + `.
Its reason and retry, and the run's, are the tokens above, or null.
`)
	b.WriteString(runJSONDoc)
	b.WriteString(`
## The old codes

Earlier releases of skein exited with sysexits' codes, and a script that branched on
them reads these instead:

| Was | Now |
|---|---|
| 2, drift: ` + "`plan`" + ` or ` + "`config diff`" + ` found a difference | 0, with the difference printed; ` + "`" + `agent diff --json` + "`" + ` says ` + "`" + `differs` + "`" + ` |
| 64, usage | 2, usage |
| 69, a reading not taken | 1, failed |
| 75, refused | 5, refused, or 3, busy, where another run holds what this one needs |
| 78, skein.toml does not pass | 4, not ready, with the line to type; 1, failed, from ` + "`skein fleet check`" + ` |
`)
	return b.String()
}

// docs/exit-codes.md is skein's table of endings, written from it: each kind
// with its code, its word and its meaning, and nothing the table does not
// hold.
//
// What it costs when this fails: a script written from the doc branches on a
// code skein no longer exits with, or misses one it does.
func TestExitCodesDocumented(t *testing.T) {
	t.Parallel()
	path := filepath.Join("..", "..", "..", "docs", "exit-codes.md")
	want := exitDoc()
	if os.Getenv("SKEIN_GOLDEN") == "write" {
		if err := os.WriteFile(path, []byte(want), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != want {
		t.Errorf("docs/exit-codes.md is not skein's table of endings: SKEIN_GOLDEN=write go test ./internal/tooling/repo -run '^TestExitCodesDocumented$' writes it")
	}
}

// numberedExits is each place in src where an exit code is a number other
// than 0: what a function returns last, where it returns an int, and what
// os.Exit, exitErr or exitCode is given. A code comes from the table
// by its kind.
func numberedExits(name string, src []byte) ([]string, error) {
	return numberedExitsBut(name, src, nil)
}

// numberedExitsBut is numberedExits, leaving out the functions counts names,
// whose int is a count and no exit code; each one it saw is marked true.
func numberedExitsBut(name string, src []byte, counts map[string]bool) ([]string, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, name, src, 0)
	if err != nil {
		return nil, err
	}
	var out []string
	number := func(e ast.Expr) bool {
		lit, ok := e.(*ast.BasicLit)
		return ok && lit.Kind == token.INT && lit.Value != "0"
	}
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Body == nil || fn.Type.Results == nil {
			continue
		}
		res := fn.Type.Results.List
		if id, ok := res[len(res)-1].Type.(*ast.Ident); !ok || id.Name != "int" {
			continue
		}
		if _, ok := counts[fn.Name.Name]; ok {
			counts[fn.Name.Name] = true
			continue
		}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			if _, lit := n.(*ast.FuncLit); lit {
				return false
			}
			if r, ok := n.(*ast.ReturnStmt); ok && len(r.Results) > 0 && number(r.Results[len(r.Results)-1]) {
				out = append(out, fmt.Sprintf("%s: %s returns a number", fset.Position(r.Pos()), fn.Name.Name))
			}
			return true
		})
	}
	ast.Inspect(f, func(n ast.Node) bool {
		c, ok := n.(*ast.CallExpr)
		if !ok || len(c.Args) != 1 || !number(c.Args[0]) {
			return true
		}
		switch fun := c.Fun.(type) {
		case *ast.SelectorExpr:
			if x, ok := fun.X.(*ast.Ident); ok && x.Name == "os" && fun.Sel.Name == "Exit" {
				out = append(out, fmt.Sprintf("%s: os.Exit is given a number", fset.Position(c.Pos())))
			}
		case *ast.Ident:
			if fun.Name == "exitErr" || fun.Name == "exitCode" {
				out = append(out, fmt.Sprintf("%s: %s is given a number", fset.Position(c.Pos()), fun.Name))
			}
		}
		return true
	})
	return out, nil
}

// No command makes its exit code from a number: each one comes from skein's
// table by its kind, so the table, the doc and the binary say the
// same thing.
//
// What it costs when this fails: a command exits 75 again, a code the table
// does not hold and no script reading docs/exit-codes.md knows.
func TestNoExitCodeIsANumber(t *testing.T) {
	t.Parallel()
	plant := []byte("package cmd\n\nimport \"os\"\n\nfunc Stop() int { return 75 }\nfunc proven() int { return 1 }\nfunc Main() { os.Exit(64) }\n")
	got, err := numberedExits("plant.go", plant)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || !strings.Contains(got[0], "Stop returns a number") || !strings.Contains(got[1], "proven returns a number") ||
		!strings.Contains(got[2], "os.Exit is given a number") {
		t.Fatalf("the plant's numbered exits read as %q, want Stop's and proven's returns and os.Exit's argument", got)
	}
	// counts are the functions of the surface whose int is a count, not an
	// exit code. The list only shrinks: a name no file holds any more fails.
	counts := map[string]bool{
		"moveUnits": false, // 1 when the Engine's unit could not be moved, which setup adds to its own
	}
	seen := 0
	// where a command's exit code is made: the command files, the tree that
	// runs them, main and its wiring
	for _, dir := range []string{
		filepath.Join("..", "..", "cli", "cmd"),
		filepath.Join("..", "..", "surfaces", "cli", "root"),
		filepath.Join("..", "..", "..", "cmd", "skein"),
		filepath.Join("..", "..", "..", "cmd", "internal", "wire"),
	} {
		files, err := filepath.Glob(filepath.Join(dir, "*.go"))
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			if strings.HasSuffix(f, "_test.go") {
				continue
			}
			src, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			seen++
			found, err := numberedExitsBut(f, src, counts)
			if err != nil {
				t.Fatal(err)
			}
			for _, s := range found {
				t.Errorf("%s: give it the table's code by kind, ending.Code or ending.As", s)
			}
		}
	}
	if seen == 0 {
		t.Fatal("no file of the command surface was read, so this checked nothing")
	}
	for name, found := range counts {
		if !found {
			t.Errorf("%s is listed as a count, and no function of the surface has that name now: take it off the list", name)
		}
	}
}
