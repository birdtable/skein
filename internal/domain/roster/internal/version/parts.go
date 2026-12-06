package version

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

// Inputs are what a configuration version is built from: the effective
// config's values, each instruction file by its level, path and digest, the
// hooks, the rules and the template, the runtime with its version ("" where
// it could not be read), the model, skein's own version and the digest of
// the machine's profile. A source that does not exist yet is left empty.
type Inputs struct {
	Config         map[string]any `json:"config"`
	Instructions   []Instruction  `json:"instructions"`
	Hooks          []Hook         `json:"hooks,omitempty"`
	Rules          []Rule         `json:"rules,omitempty"`
	Template       *Template      `json:"template,omitempty"`
	Runtime        Runtime        `json:"runtime"`
	Model          string         `json:"model,omitempty"`
	Skein          string         `json:"skein,omitempty"`
	MachineProfile string         `json:"machine_profile,omitempty"`
}

// An Instruction is one instruction file. Its path is never part of the id:
// one file at two paths, on two machines, is one configuration.
type Instruction struct {
	Level  string `json:"level"`
	Path   string `json:"path"`
	Digest string `json:"digest"`
}

// A Hook is one hook by its name, the digest of what it runs and its mode.
type Hook struct {
	Name   string `json:"name"`
	Digest string `json:"digest"`
	Mode   string `json:"mode"`
}

// A Rule is one rule by its key, the level that set it and the digest of its
// value.
type Rule struct {
	Key         string `json:"key"`
	Level       string `json:"level"`
	ValueDigest string `json:"value_digest"`
}

// A Template is the template a roster was made from.
type Template struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Digest  string `json:"digest"`
}

// A Runtime is the agent CLI, with its version "" where it could not be read.
type Runtime struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// A Kind is what a part is of.
type Kind string

// The kinds of part, each always in the canonical form: a kind with no
// source yet is there as its empty part, so the id keeps one shape.
const (
	KindConfig      Kind = "config"
	KindInstruction Kind = "instruction"
	KindHook        Kind = "hook"
	KindRule        Kind = "rule"
	KindTemplate    Kind = "template"
	KindRuntime     Kind = "runtime"
	KindModel       Kind = "model"
	KindSkein       Kind = "skein"
	KindMachine     Kind = "machine"
)

// Kinds are every kind of part, in their order.
func Kinds() []Kind {
	return []Kind{KindConfig, KindInstruction, KindHook, KindRule, KindTemplate, KindRuntime, KindModel, KindSkein, KindMachine}
}

// A Part is one input of a version, as a config_parts row holds it. Fields a
// kind has no use for are "".
type Part struct {
	Kind        Kind   `json:"part_kind"`
	Name        string `json:"name"`
	Digest      string `json:"digest"`
	Level       string `json:"level"`
	Mode        string `json:"mode"`
	ValueDigest string `json:"value_digest"`
}

// Unread is the word a runtime version that could not be read is hashed as,
// so an unread version is never the id of a read one.
const Unread = "unread"

// Parts are the version's parts, one or more of every kind, unsorted.
func Parts(in Inputs) []Part {
	ps := []Part{{Kind: KindConfig, Name: "effective", Digest: digestJSON(in.Config)}}
	ps = append(ps, empty(KindInstruction, len(in.Instructions))...)
	for _, x := range in.Instructions {
		ps = append(ps, Part{Kind: KindInstruction, Name: x.Level, Level: x.Level, Digest: x.Digest})
	}
	ps = append(ps, empty(KindHook, len(in.Hooks))...)
	for _, h := range in.Hooks {
		ps = append(ps, Part{Kind: KindHook, Name: h.Name, Digest: h.Digest, Mode: h.Mode})
	}
	ps = append(ps, empty(KindRule, len(in.Rules))...)
	for _, r := range in.Rules {
		ps = append(ps, Part{Kind: KindRule, Name: r.Key, Level: r.Level, ValueDigest: r.ValueDigest})
	}
	tp := Part{Kind: KindTemplate}
	if t := in.Template; t != nil {
		tp.Name, tp.Digest, tp.ValueDigest = t.Name, t.Digest, digest(t.Version)
	}
	v := in.Runtime.Version
	if v == "" {
		v = Unread
	}
	return append(ps, tp,
		Part{Kind: KindRuntime, Name: in.Runtime.Name, ValueDigest: digest(v)},
		Part{Kind: KindModel, Name: in.Model},
		Part{Kind: KindSkein, Name: in.Skein},
		Part{Kind: KindMachine, Digest: in.MachineProfile},
	)
}

// empty is the empty part of a kind when it has no source (n is 0), and none
// otherwise.
func empty(k Kind, n int) []Part {
	if n > 0 {
		return nil
	}
	return []Part{{Kind: k}}
}

func digest(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// digestJSON is the digest of v's JSON, whose object keys encoding/json
// writes sorted. A value JSON cannot hold digests as "", never as a guess.
func digestJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return digest(string(b))
}
