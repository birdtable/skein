// Package runs is attribution's rule for where one run ends and the next
// begins. It does no I/O: every feeder asks it, and
// none decides alone.
package runs

import "github.com/birdtable/skein/internal/domain/attribution/contract"

// Boundary says whether next is in prev's run or opens a new one. A run is
// one agent's work on one item under one configuration version, so a resume
// and a subagent spawn stay in it, and a changed item or configuration
// version opens another. An event with no item is in an unattributed run,
// never put onto prev's item. A zero prev is no run before next.
func Boundary(prev, next contract.Facts) contract.Boundary {
	b := contract.Boundary{Item: next.Item, Unattributed: next.Item == ""}
	switch {
	case prev == contract.Facts{}:
		b.New, b.Why = true, contract.WhyFirst
	case prev.Agent != next.Agent:
		b.New, b.Why = true, contract.WhyAgent
	case prev.Item != next.Item:
		b.New, b.Why = true, contract.WhyItem
	case prev.Config != next.Config:
		b.New, b.Why = true, contract.WhyConfig
	case next.Item == "":
		b.Why = contract.WhyNoItems
	default:
		b.Why = contract.WhySame
	}
	return b
}
