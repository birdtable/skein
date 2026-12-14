package words

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/birdtable/skein/internal/facts/ledger"
)

// ledgerActions are the string constants of facts/ledger's action list
// (words.go), read from its source, since facts/ledger sits below this
// package and the list must not drift from what the ledger writes.
func ledgerActions(t *testing.T) map[string]string {
	t.Helper()
	path := filepath.Join("..", "..", "facts", "ledger", "words.go")
	f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, d := range f.Decls {
		g, ok := d.(*ast.GenDecl)
		if !ok || g.Tok != token.CONST {
			continue
		}
		for _, s := range g.Specs {
			v := s.(*ast.ValueSpec)
			for i, n := range v.Names {
				if lit, ok := v.Values[i].(*ast.BasicLit); ok && lit.Kind == token.STRING {
					word, err := strconv.Unquote(lit.Value)
					if err != nil {
						t.Fatal(err)
					}
					out[n.Name] = word
				}
			}
		}
	}
	if len(out) == 0 {
		t.Fatalf("%s has no action constants, so this test reads nothing", path)
	}
	return out
}

// Every action the ledger writes today is in LedgerKinds with the release
// that first carried it, and a kind this build does not write is listed with
// none: no kind twice, and no written one without a release.
//
// What it costs when this fails: a new action word goes into the ledger
// with no row, and a verifier that reads the list refuses a line skein
// itself wrote.
func TestLedgerKinds(t *testing.T) {
	listed := map[string]string{}
	for _, k := range LedgerKinds {
		if _, twice := listed[k.Kind]; twice {
			t.Errorf("%q is listed twice", k.Kind)
		}
		listed[k.Kind] = k.Since
	}
	for name, word := range ledgerActions(t) {
		since, ok := listed[word]
		if !ok {
			t.Errorf("ledger.%s (%q) has no row in LedgerKinds", name, word)
		} else if since == "" {
			t.Errorf("ledger.%s (%q) is written today and has no release", name, word)
		}
	}
	for kind, since := range map[string]string{"started": "v0.1.0", "fast-forwarded": "v0.1.7", "tombstone": "", "decision": "", "decisions.digest": "", "memory.write": "", "brief": ""} {
		if listed[kind] != since {
			t.Errorf("%q since %q, want %q", kind, listed[kind], since)
		}
	}
}

// A kind outside the list must be namespaced: acme.reconciled is a team's
// own and passes, every listed kind passes, and a bare word, an empty one,
// a dot at either end or a spaced one is refused.
//
// What it costs when this fails: a team's hook writes "closed" or
// "reconciled" bare, and its lines read as skein's own actions.
func TestKindOK(t *testing.T) {
	for _, k := range LedgerKinds {
		if !KindOK(k.Kind) {
			t.Errorf("listed %q is refused", k.Kind)
		}
	}
	for kind, want := range map[string]bool{
		"acme.reconciled": true, "acme.ci.passed": true,
		"reconciled": false, "": false, ".reconciled": false, "acme.": false, "acme .reconciled": false, "Started": false,
	} {
		if got := KindOK(kind); got != want {
			t.Errorf("KindOK(%q) = %v, want %v", kind, got, want)
		}
	}
}

// The ledger's writer, its check filled with KindOK as the wiring fills it,
// refuses a bare unlisted action by name and passes a listed or a
// namespaced one.
func TestTheLedgerRefusesAnUnlistedKind(t *testing.T) {
	ledger.KindOK = KindOK
	t.Cleanup(func() { ledger.KindOK = nil })
	if err := ledger.CheckKind("reconciled"); !errors.Is(err, ledger.ErrKind) {
		t.Errorf("a bare unlisted kind: %v", err)
	}
	for _, kind := range []string{ledger.Started, ledger.FastForwarded, "acme.reconciled"} {
		if err := ledger.CheckKind(kind); err != nil {
			t.Errorf("%q: %v", kind, err)
		}
	}
}

// Every action word skein's rounds write through the ledger passes its
// writer's check, as the wiring fills it with KindOK. A word left out is
// refused by name and the line is lost, which the writer's callers drop.
//
// What it costs when this fails: a relinked line was never recorded, so
// every round read the run as never relinked and typed /remote-control into
// each idle session again, over the panel it had opened.
func TestTheLedgerTakesTheRelinkedLine(t *testing.T) { //nolint:paralleltest // it swaps the ledger package's one KindOK
	ledger.KindOK = KindOK
	t.Cleanup(func() { ledger.KindOK = nil })
	for _, kind := range []string{ledger.Relinked, ledger.Started, ledger.Resumed, ledger.Adopted} {
		if err := ledger.CheckKind(kind); err != nil {
			t.Errorf("%q: %v", kind, err)
		}
	}
}
