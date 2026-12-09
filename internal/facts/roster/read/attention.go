package read

// A team's attention keys in skein.toml's [teams.<team>]: attention, how
// many items of the operator's attention the team may hold open at once and
// whether over it warns or refuses (ruling 6); review_budget, the review
// time the team may ask of a person in a period; and review_cap, R4's count
// of open reviews, counted under the cap as before and no alias of
// review_budget. The keys are security class, since refuse stops starts, so
// a value of the wrong shape is a finding and never read as a default. The
// mode is kept as written, warn when unset: whether a word is a mode is the
// domain's to judge (domain/roster.AttentionFindings). A team's other keys
// are the formation's, and this reader leaves them to it.

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

// The team keys this reader takes, and attention's own.
const (
	KeyAttention  = "attention"
	KeyReviewCap  = "review_cap"
	KeyOpen       = "open"
	teamsTable    = "teams"
	attentionHelp = `a table such as { open = 5, mode = "warn" }`
)

// The periods a review_budget is spent over.
const (
	PerDay  = "day"
	PerWeek = "week"
)

// ModeWarn is the mode of a team's attention that names none.
const ModeWarn = "warn"

// An AttentionLimit is a team's attention: the items it may hold open, and
// its mode as written (ModeWarn when the key names none).
type AttentionLimit struct {
	Open int
	Mode string
	// ModeAt is where the mode was written; the zero Source when the key
	// names none and the mode is ModeWarn.
	At, ModeAt Source
}

// A ReviewBudget is the review time a team may ask for in each period, as
// "90m/day" writes it.
type ReviewBudget struct {
	Time time.Duration
	Per  string
	At   Source
}

// A TeamAttention is what one team sets of the three keys; a key it leaves
// out is nil.
type TeamAttention struct {
	Attention    *AttentionLimit
	ReviewBudget *ReviewBudget
	// ReviewCap is R4's count of open reviews, at CapAt.
	ReviewCap *int
	CapAt     Source
}

// Attention reads the attention keys of each team in src, skein.toml shown
// as show, by team. A team that sets none of them is absent. A file TOML
// cannot parse is an error naming its line; a key of the wrong shape is a
// finding, and that key is left out.
func Attention(show string, src []byte) (map[string]TeamAttention, []Finding, error) {
	m, err := Tree(show, src)
	if err != nil {
		return nil, nil, err
	}
	lines := keyLines(src)
	at := func(path string) Source { return Source{Level: Project, File: show, Line: lineOf(lines, path)} }
	out := map[string]TeamAttention{}
	teams, ok := m[teamsTable].(map[string]any)
	if !ok {
		return out, nil, nil
	}
	var finds []Finding
	for _, name := range slices.Sorted(maps.Keys(teams)) {
		t, ok := teams[name].(map[string]any)
		if !ok {
			continue // the formation's to refuse
		}
		ta, set, f := teamAttentionOf(t, teamsTable+"."+name+".", at)
		finds = append(finds, f...)
		if set {
			out[name] = ta
		}
	}
	slices.SortStableFunc(finds, func(a, b Finding) int { return a.At.Line - b.At.Line })
	return out, finds, nil
}

// teamAttentionOf reads one team's table t, its keys under path: what it
// sets, whether it sets any, and a finding for each key of the wrong shape.
func teamAttentionOf(t map[string]any, path string, at func(string) Source) (TeamAttention, bool, []Finding) {
	var finds []Finding
	var ta TeamAttention
	var set bool
	if v, ok := t[KeyAttention]; ok {
		a, why := attentionOf(v, path+KeyAttention, at)
		if why != "" {
			finds = append(finds, Finding{At: at(path + KeyAttention), Key: KeyAttention, Text: path + KeyAttention + ": " + why})
		} else {
			ta.Attention, set = &a, true
		}
	}
	if v, ok := t[KeyReviewBudget]; ok {
		b, why := reviewBudgetOf(v)
		if why != "" {
			finds = append(finds, Finding{At: at(path + KeyReviewBudget), Key: KeyReviewBudget, Text: path + KeyReviewBudget + ": " + why})
		} else {
			b.At = at(path + KeyReviewBudget)
			ta.ReviewBudget, set = &b, true
		}
	}
	if v, ok := t[KeyReviewCap]; ok {
		n, isInt := v.(int64)
		if !isInt || n < 1 {
			finds = append(finds, Finding{At: at(path + KeyReviewCap), Key: KeyReviewCap, Text: path + KeyReviewCap + ": a count of open reviews, 1 or more"})
		} else {
			c := int(n)
			ta.ReviewCap, ta.CapAt, set = &c, at(path+KeyReviewCap), true
		}
	}
	return ta, set, finds
}

// attentionOf reads attention's inline table, and says why when it can't.
func attentionOf(v any, path string, at func(string) Source) (AttentionLimit, string) {
	t, ok := v.(map[string]any)
	if !ok {
		return AttentionLimit{}, attentionHelp
	}
	a := AttentionLimit{Mode: ModeWarn, At: at(path)}
	for _, k := range slices.Sorted(maps.Keys(t)) {
		switch k {
		case KeyOpen:
			n, ok := t[k].(int64)
			if !ok || n < 1 {
				return AttentionLimit{}, "open is a count of items, 1 or more"
			}
			a.Open = int(n)
		case KeyMode:
			s, ok := t[k].(string)
			if !ok {
				return AttentionLimit{}, "mode is a word in quotes, warn or refuse"
			}
			a.Mode, a.ModeAt = s, at(path+"."+KeyMode)
		default:
			return AttentionLimit{}, fmt.Sprintf("attention holds open and mode, not %s", k)
		}
	}
	if a.Open == 0 {
		return AttentionLimit{}, "attention needs open, the items the team may hold open: " + attentionHelp
	}
	return a, ""
}

// reviewBudgetOf reads "<duration>/<period>", and says why when it can't.
func reviewBudgetOf(v any) (ReviewBudget, string) {
	const help = `a duration per day or per week in quotes, such as "90m/day" or "6h/week"`
	s, ok := v.(string)
	if !ok {
		return ReviewBudget{}, help
	}
	d, per, found := strings.Cut(s, "/")
	if !found || (per != PerDay && per != PerWeek) {
		return ReviewBudget{}, fmt.Sprintf("%q: %s", s, help)
	}
	t, err := time.ParseDuration(d)
	if err != nil || t <= 0 {
		return ReviewBudget{}, fmt.Sprintf("%q: %q is no duration: %s", s, d, help)
	}
	return ReviewBudget{Time: t, Per: per}, ""
}
