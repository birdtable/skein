package formation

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
	reader, err := spec.WiredConfigFiles()
	if err != nil {
		return nil // no reader wired reads nothing, as an unreadable folder; config.Load refuses it
	}
	files, err := reader.List(filepath.Join(filepath.Dir(f.path), KindsDir))
	if err != nil {
		return nil
	}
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
			m := ownKeys(filepath.Join(filepath.Dir(f.path), KindsDir, file))
			k := &out[i]
			k.Summary, k.Model, k.Runtime, k.Account = fileStr(m, "summary"), fileStr(m, "model"), fileStr(m, "runtime"), fileStr(m, "account")
			k.Context, k.Max = fileNum(m, "context"), fileNum(m, "max")
			if w, ok := m["worktree"].(bool); ok {
				k.Worktree = w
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
		m := ownKeys(filepath.Join(filepath.Dir(f.path), AgentsDir, a.Name+".toml"))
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

func fileStr(m map[string]any, k string) string {
	if s, ok := m[k].(string); ok {
		return s
	}
	return ""
}

func fileNum(m map[string]any, k string) int {
	if n, ok := m[k].(int64); ok {
		return int(n)
	}
	return 0
}
