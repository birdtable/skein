package repo

import (
	"slices"
	"strings"
	"testing"
)

// plainAllowed is the one package of a barred tree cmd/skein-plain may
// link, ruled 1 Nov: the launcher fake it registers.
const plainAllowed = "internal/adapters/launcher/fake"

// plainBarred are the trees cmd/skein-plain may not link (010 P12): every
// runtime, launcher and service adapter, and the legacy launcher and
// runtime packages while they exist.
func plainBarred() []string {
	return []string{"internal/adapters/runtime", "internal/adapters/launcher", "internal/adapters/service", "internal/launcher", "internal/runtime"}
}

// plainClosure is every package of the module that pkg links, pkg among
// them, each with the import that first reached it, read from imports.
func plainClosure(module, pkg string, imports map[string][]string) map[string]string {
	by := map[string]string{pkg: ""}
	queue := []string{pkg}
	for len(queue) > 0 {
		p := queue[0]
		queue = queue[1:]
		for _, d := range imports[p] {
			if _, seen := by[d]; seen || !strings.HasPrefix(d, module+"/") {
				continue
			}
			by[d] = p
			queue = append(queue, d)
		}
	}
	return by
}

// plainFaults are the packages of closure under a barred tree, each named
// with the chain of imports that links it from cmd/skein-plain.
func plainFaults(module string, closure map[string]string) []string {
	var out []string
	for p := range closure {
		rel := strings.TrimPrefix(p, module+"/")
		barred := slices.ContainsFunc(plainBarred(), func(b string) bool { return rel == b || strings.HasPrefix(rel, b+"/") })
		if !barred || rel == plainAllowed {
			continue
		}
		chain := []string{rel}
		for at := closure[p]; at != ""; at = closure[at] {
			chain = append([]string{strings.TrimPrefix(at, module+"/")}, chain...)
		}
		out = append(out, rel+" is linked into cmd/skein-plain, by "+strings.Join(chain, " -> ")+": the core reaches a runtime, launcher or service only through kernel/spec, wired in cmd/skein (010 P12)")
	}
	slices.Sort(out)
	return out
}

// cmd/skein-plain builds the same command tree as cmd/skein with the
// recorded launcher fake as its one adapter: its closure over the module
// links no runtime, launcher or service adapter but the fake, nor the
// legacy launcher or runtime, so the runtime and service slots have
// nothing to be filled with (010 P12, 010 line 604).
//
// What it costs when this fails: the core reaches the vendor again, and
// nothing says so until a second runtime cannot be added without it.
func TestSkeinPlainLinksNoRuntimeOrLauncher(t *testing.T) {
	t.Parallel()
	module, imports := goImports(t)
	plain := module + "/cmd/skein-plain"
	if _, ok := imports[plain]; !ok {
		t.Fatalf("go list found no %s, so there is no plain build to hold", plain)
	}
	closure := plainClosure(module, plain, imports)
	for _, want := range []string{module + "/internal/surfaces/cli/root", module + "/" + plainAllowed} {
		if _, ok := closure[want]; !ok {
			t.Errorf("cmd/skein-plain does not link %s: it builds the command tree and registers the fake", want)
		}
	}
	for _, f := range plainFaults(module, closure) {
		t.Error(f)
	}
}

// The check against planted imports: a launcher adapter two imports deep
// is named with its chain, the fake and a package outside the barred trees
// are not, and a tree's name as a prefix of another's is not barred.
func TestSkeinPlainFaultsNameTheChain(t *testing.T) {
	t.Parallel()
	m := "example.com/acme"
	imports := map[string][]string{
		m + "/cmd/skein-plain":                 {m + "/internal/surfaces/cli/root", m + "/internal/adapters/launcher/fake"},
		m + "/internal/surfaces/cli/root":      {m + "/internal/cli/cmd", "os"},
		m + "/internal/cli/cmd":                {m + "/internal/adapters/launcher/tmux", m + "/internal/runtimes", m + "/internal/kernel/spec"},
		m + "/internal/adapters/launcher/tmux": {m + "/internal/kernel/spec"},
	}
	got := plainFaults(m, plainClosure(m, m+"/cmd/skein-plain", imports))
	if len(got) != 1 || !strings.HasPrefix(got[0], "internal/adapters/launcher/tmux is linked into cmd/skein-plain, by cmd/skein-plain -> internal/surfaces/cli/root -> internal/cli/cmd -> internal/adapters/launcher/tmux:") {
		t.Errorf("faults %q", got)
	}
}
