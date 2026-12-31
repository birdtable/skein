package perf

// The silent budget's plants: a regression built into a real Engine and its
// skein-database, so the hosted run shows each limit goes red on one, and not only
// that a judge would. The run is the acceptance case
// TestTheSilentBudgetRedsAPlantedRegression.

import "fmt"

// A Plant is one figure a planted regression moves, and the least it adds.
type Plant struct {
	Name string
	Of   string
	Adds float64
}

// CheckPlanted is each of plants that limits let through, one line each: none
// is a pass, every plant red. A figure not measured, not read or with no
// limit lets its plant through; so does one within its limit; and one over
// its limit by less than its plant adds in all was not red for the plant. A
// figure whose CPU has no limit is held to its plant's own size alone.
func CheckPlanted(measured []Figure, limits SilentLimits, plants []Plant) []string {
	var out []string
	for _, p := range plants {
		f := Figure{Name: p.Name, Of: p.Of, Unread: "not measured"}
		for _, m := range measured {
			if m.Name == p.Name && m.Of == p.Of {
				f = m
			}
		}
		l := limits.held(f)
		most := l.Limit
		var why string
		switch {
		case !f.Read:
			why = "unread (" + f.Unread + ")"
		case most == nil && (l.ByCPU == nil || l.CPU == ""):
			why = "no limit holds it"
		case most != nil && f.Value <= *most:
			why = figureNum(f.Value) + " is within its limit of " + figureNum(*most)
		case f.Value < p.Adds:
			why = figureNum(f.Value) + " is less than the plant adds, " + figureNum(p.Adds)
		default:
			continue
		}
		out = append(out, fmt.Sprintf("%s %s: the plant is not red: %s", p.Of, p.Name, why))
	}
	return out
}
