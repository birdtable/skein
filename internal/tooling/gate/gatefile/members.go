package gatefile

import (
	"fmt"
	"slices"
	"strconv"
)

// Tiers is the gate's tiers in order: each runs its own members and the tiers'
// before it. on-demand runs only when a person asks for its member by name.
func Tiers() []string { return []string{"pre-commit", "pre-push", "verify", "release"} }

// yes is a row's true.
const yes = "true"

// OnDemand is the tier of what no hook runs.
const OnDemand = "on-demand"

// A Member is one row of gate/members.yaml.
type Member struct {
	ID, Tier, Kind, Run string
	Cost, Weight        int
	OS, After           []string
	Net                 bool
	// Full is a member a branch push leaves to the push to main
	// (HATCH_HOOK_FULL), as make check-fast leaves accept to make check.
	Full bool
	// GoProof is a member the Linux box's proof of a tree's Go tiers (go,
	// race, accept, lint, fuzz) stands for, which a release on that tree
	// skips, as scripts/release ran make release-mac without RELEASE_GO (#888).
	GoProof bool
	// Compiles is a branch member that starts a compiler or a test (go
	// list, go test, a type-check), which a light push leaves to the
	// hosted run: machine.toml's [push] gate = "light".
	Compiles bool
	// Required is a member no system skips: what it would have caught cannot
	// be taken back, so where it can't run it is red.
	Required bool
	Line     int
}

// Members reads gate/members.yaml at path.
func Members(path string) ([]Member, error) {
	rows, err := Read(path, "members")
	if err != nil {
		return nil, err
	}
	var out []Member
	seen := map[string]bool{}
	for _, r := range rows {
		m, err := member(r)
		if err != nil {
			return nil, err
		}
		if seen[m.ID] {
			return nil, fmt.Errorf("line %d: member %s twice", r.Line, m.ID)
		}
		seen[m.ID] = true
		out = append(out, m)
	}
	return out, nil
}

// member is one row as a Member, whole: an id, a kind, a run, a known tier, a
// system, a cost above 0 and a weight above 0 (1 when the row has none).
func member(r Row) (Member, error) {
	m := Member{ID: r.Str("id"), Tier: r.Str("tier"), Kind: r.Str("kind"), Run: r.Str("run"),
		OS: r.List("os"), After: r.List("after"), Net: r.Str("net") == yes, Full: r.Str("full") == yes, GoProof: r.Str("proof") == "go",
		Compiles: r.Str("compiles") == yes, Required: r.Str("required") == yes, Line: r.Line}
	if m.ID == "" || m.Run == "" || m.Kind == "" {
		return m, fmt.Errorf("line %d: a member has an id, a kind and a run", r.Line)
	}
	if !slices.Contains(Tiers(), m.Tier) && m.Tier != OnDemand {
		return m, fmt.Errorf("line %d: %s's tier %q is none of %v or %s", r.Line, m.ID, m.Tier, Tiers(), OnDemand)
	}
	if len(m.OS) == 0 {
		return m, fmt.Errorf("line %d: %s names no os", r.Line, m.ID)
	}
	var err error
	if m.Cost, err = strconv.Atoi(r.Str("cost")); err != nil || m.Cost <= 0 {
		return m, fmt.Errorf("line %d: %s's cost %q is not a whole number of seconds above 0", r.Line, m.ID, r.Str("cost"))
	}
	m.Weight = 1
	if w := r.Str("weight"); w != "" {
		if m.Weight, err = strconv.Atoi(w); err != nil || m.Weight <= 0 {
			return m, fmt.Errorf("line %d: %s's weight %q is not a whole number above 0", r.Line, m.ID, w)
		}
	}
	return m, nil
}

// In is the members a run of tier runs: its own and every tier's before it;
// on-demand's own alone.
func In(members []Member, tier string) []Member {
	var out []Member
	upTo := slices.Index(Tiers(), tier)
	for _, m := range members {
		if i := slices.Index(Tiers(), m.Tier); (tier == OnDemand && m.Tier == OnDemand) || (upTo >= 0 && i >= 0 && i <= upTo) {
			out = append(out, m)
		}
	}
	return out
}

// A Budget is one row of gate/budgets.yaml: a unit's limit in seconds and
// why it is that number.
type Budget struct {
	ID     string
	Limit  float64
	Reason string
	Line   int
}

// Budgets reads gate/budgets.yaml at path.
func Budgets(path string) (map[string]Budget, error) {
	rows, err := Read(path, "budgets")
	if err != nil {
		return nil, err
	}
	return budgets(rows)
}

// ParseBudgets is the budgets of text, gate/budgets.yaml's shape.
func ParseBudgets(text string) (map[string]Budget, error) {
	rows, err := Parse(text, "budgets")
	if err != nil {
		return nil, err
	}
	return budgets(rows)
}

func budgets(rows []Row) (map[string]Budget, error) {
	out := map[string]Budget{}
	for _, r := range rows {
		b := Budget{ID: r.Str("id"), Reason: r.Str("reason"), Line: r.Line}
		l, err := strconv.ParseFloat(r.Str("limit"), 64)
		if err != nil || l <= 0 || b.ID == "" || b.Reason == "" {
			return nil, fmt.Errorf("line %d: a budget is {id: <unit>, limit: <seconds>, ..., reason: \"<why>\"}", r.Line)
		}
		if _, dup := out[b.ID]; dup {
			return nil, fmt.Errorf("line %d: budget %s twice", r.Line, b.ID)
		}
		b.Limit = l
		out[b.ID] = b
	}
	return out, nil
}
