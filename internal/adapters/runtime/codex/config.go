package codex

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"github.com/birdtable/skein/internal/kernel/keyclass"
	"github.com/birdtable/skein/internal/kernel/nearest"
)

// The keys of [runtime.codex] and the values the two
// that guard a session may hold. approval_policy also takes a table, codex's
// granular form, whose own keys are codex's to read.
const (
	KeySandboxMode    = "sandbox_mode"
	KeyApprovalPolicy = "approval_policy"
)

// SandboxModes and ApprovalPolicies are the values codex documents for the
// two keys; a value outside them is refused, never passed on (R9).
func SandboxModes() []string { return []string{"read-only", "workspace-write", "danger-full-access"} }

// ApprovalPolicies is SandboxModes' pair for approval_policy.
func ApprovalPolicies() []string {
	return []string{"untrusted", "on-failure", "on-request", "never"}
}

// Config is what a kind's or an agent's [runtime.codex] table says. A key
// the table leaves out is "": codex's own default stands.
type Config struct {
	SandboxMode    string
	ApprovalPolicy string // "granular" where the table holds codex's granular form
}

// A Warning is a key skein does not know, read past (#1780), at its line.
type Warning struct {
	Line int
	Msg  string
}

// ParseConfig reads the [runtime.codex] table of file's text src. Each
// refusal is an error naming file and line, joined; an unknown key is a
// Warning with the key nearest it, except where it is, or nearly is, a
// security-class key (sandbox_mode, approval_policy): that one is refused
// (keyclass, #1780), since a guard ignored in silence is the dangerous
// failure (R9). A file that writes runtime = "codex" beside a [runtime.codex]
// table is one finding, naming the line and the `use` form.
func ParseConfig(file string, src []byte) (Config, []Warning, error) {
	lines := scan(src)
	if lines.runtimeLine > 0 && lines.codexHeader > 0 {
		return Config{}, nil, fmt.Errorf("%s:%d: runtime = \"codex\" cannot hold a [runtime.codex] table: write [runtime] use = \"codex\" and keep the table", file, lines.runtimeLine)
	}
	var doc struct {
		Runtime struct {
			Codex map[string]any `toml:"codex"`
		} `toml:"runtime"`
	}
	if err := toml.Unmarshal(src, &doc); err != nil {
		return Config{}, nil, fmt.Errorf("%s: %w", file, err)
	}
	var (
		cfg   Config
		warns []Warning
		errs  []error
	)
	at := func(k string) int { return lines.keys[k] }
	refuse := func(k, format string, args ...any) {
		errs = append(errs, fmt.Errorf("%s:%d: %s", file, at(k), fmt.Sprintf(format, args...)))
	}
	known := []string{KeySandboxMode, KeyApprovalPolicy}
	for _, k := range slices.Sorted(mapKeys(doc.Runtime.Codex)) {
		v := doc.Runtime.Codex[k]
		switch k {
		case KeySandboxMode:
			cfg.SandboxMode = oneOf(k, v, SandboxModes(), refuse)
		case KeyApprovalPolicy:
			if _, table := v.(map[string]any); table {
				cfg.ApprovalPolicy = "granular"
				continue
			}
			cfg.ApprovalPolicy = oneOf(k, v, ApprovalPolicies(), refuse)
		default:
			near := nearest.Name(k, known)
			msg := k + " is not a key of [runtime.codex]"
			if near != "" {
				msg += ". Did you mean " + near + "?"
			}
			if keyclass.Refused([]string{"runtime", "codex", k}, near) {
				refuse(k, "%s", msg)
				continue
			}
			warns = append(warns, Warning{Line: at(k), Msg: msg})
		}
	}
	return cfg, warns, errors.Join(errs...)
}

// oneOf is v where it is one of allowed, else "" after refusing it with the
// nearest allowed value.
func oneOf(key string, v any, allowed []string, refuse func(key, format string, args ...any)) string {
	s, ok := v.(string)
	if !ok {
		refuse(key, "%s is %v, not one of %s", key, v, strings.Join(allowed, ", "))
		return ""
	}
	if slices.Contains(allowed, s) {
		return s
	}
	msg := fmt.Sprintf("%s = %q is not one of %s", key, s, strings.Join(allowed, ", "))
	if near := nearest.Name(s, allowed); near != "" {
		msg += ". Did you mean " + near + "?"
	}
	refuse(key, "%s", msg)
	return ""
}

func mapKeys(m map[string]any) func(func(string) bool) {
	return func(yield func(string) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

// fileLines is where a file puts what ParseConfig names.
type fileLines struct {
	runtimeLine int            // a top-level runtime = ... key
	codexHeader int            // the [runtime.codex] header
	keys        map[string]int // each key of [runtime.codex]
}

var (
	headerLine = regexp.MustCompile(`^\s*\[\s*([^\[\]]+?)\s*\]\s*(#.*)?$`)
	keyLine    = regexp.MustCompile(`^\s*([A-Za-z0-9_-]+)\s*=`)
)

// scan finds the lines by reading the text, as the roster's reader does:
// the decoder says what a file means, never where.
func scan(src []byte) fileLines {
	out := fileLines{keys: map[string]int{}}
	table := ""
	for i, text := range strings.Split(string(src), "\n") {
		n := i + 1
		if m := headerLine.FindStringSubmatch(text); m != nil {
			table = strings.ReplaceAll(m[1], " ", "")
			if table == "runtime.codex" && out.codexHeader == 0 {
				out.codexHeader = n
			}
			continue
		}
		m := keyLine.FindStringSubmatch(text)
		switch {
		case m == nil:
		case table == "" && m[1] == "runtime":
			out.runtimeLine = n
		case table == "runtime.codex":
			out.keys[m[1]] = n
		}
	}
	return out
}
