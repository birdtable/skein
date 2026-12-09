package formation

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"github.com/birdtable/skein/internal/machine"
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
	entries, err := os.ReadDir(filepath.Join(filepath.Dir(f.path), KindsDir))
	if err != nil {
		return nil
	}
	var out []Kind
	at := map[string]int{}
	for _, e := range entries {
		ext := filepath.Ext(e.Name())
		name := strings.TrimSuffix(e.Name(), ext)
		if e.IsDir() || (ext != ".toml" && ext != ".md") || !names.MatchString(name) {
			continue
		}
		i, ok := at[name]
		if !ok {
			i, at[name] = len(out), len(out)
			out = append(out, Kind{Name: name})
		}
		if ext == ".toml" {
			m := ownKeys(filepath.Join(filepath.Dir(f.path), KindsDir, e.Name()))
			k := &out[i]
			k.Summary, k.Model, k.Runtime, k.Account = fileStr(m, "summary"), fileStr(m, "model"), fileStr(m, "runtime"), fileStr(m, "account")
			k.Context, k.Max, k.TTL = fileNum(m, "context"), fileNum(m, "max"), fileStr(m, "ttl")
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

// ownKeys is the keys of the TOML file at path, none where it can't be read.
func ownKeys(path string) map[string]any {
	b, err := machine.ReadTrusted(path, machine.MaxConfig)
	if err != nil {
		return nil
	}
	m := map[string]any{}
	if toml.Unmarshal(b, &m) != nil {
		return nil
	}
	return m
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
