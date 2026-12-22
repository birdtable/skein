package roster

import (
	"path/filepath"
	"strings"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The folders beside skein.toml that hold a kind's and an agent's files.
const (
	KindsDir  = "kinds"
	AgentsDir = "agents"
)

// fileKinds is every kind kinds/ beside the roster declares, by name, each
// with the values its own kinds/<kind>.toml sets: a kinds/<kind>.md alone
// declares a kind too. A file config refuses is read for what it holds and
// no more: config says what is wrong with it.
func (f *Formation) fileKinds() []Kind {
	files := f.beside.List(filepath.Join(filepath.Dir(f.path), KindsDir))
	var out []Kind
	at := map[string]int{}
	for _, file := range files {
		ext := filepath.Ext(file)
		name := strings.TrimSuffix(file, ext)
		if (ext != ".toml" && ext != ".md") || !names.MatchString(name) {
			continue
		}
		i, ok := at[name]
		if !ok {
			i, at[name] = len(out), len(out)
			out = append(out, Kind{Name: name, filed: true})
		}
		if ext == ".toml" {
			m := f.beside.File(filepath.Join(filepath.Dir(f.path), KindsDir, file))
			k := &out[i]
			k.Summary, k.Model, k.Runtime, k.Account = fileStr(m, "summary"), fileStr(m, "model"), fileStr(m, "runtime"), fileStr(m, "account")
			k.Context, k.Max = fileNum(m, "context"), fileNum(m, "max")
			if w, _ := m.Root.Get("worktree"); w.Kind == spec.ValueBool {
				k.Worktree = w.Bool
			}
		}
	}
	return out
}

// agentFiles sets each agent's model, effort and context from its own
// agents/<name>.toml, where its [[agent]] block, which may hold none of
// them, did not.
func (f *Formation) agentFiles() {
	for i := range f.Agents {
		a := &f.Agents[i]
		if !names.MatchString(a.Name) {
			continue
		}
		m := f.beside.File(filepath.Join(filepath.Dir(f.path), AgentsDir, a.Name+".toml"))
		if a.Model == "" {
			a.Model = fileStr(m, "model")
		}
		if a.Effort == "" {
			a.Effort = fileStr(m, "effort")
		}
		if a.Context == 0 {
			a.Context = fileNum(m, "context")
		}
	}
}

func fileStr(d spec.Doc, k string) string {
	v, _ := d.Root.Get(k)
	if v.Kind != spec.ValueString {
		return ""
	}
	return v.Str
}

func fileNum(d spec.Doc, k string) int {
	v, _ := d.Root.Get(k)
	return int(v.Int)
}
