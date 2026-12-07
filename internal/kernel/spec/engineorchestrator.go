package spec

import "time"

// EngineOrchestrator records the one place that orchestrates the fleet of
// its project: the fields of Orchestrator, Machine and HandedFrom left out
// when they are none.
type EngineOrchestrator struct {
	Contract   int       `json:"contract"`
	Project    string    `json:"project"`
	Place      string    `json:"place"`
	Machine    string    `json:"machine,omitempty"`
	Since      time.Time `json:"since"`
	HandedFrom string    `json:"handed_from,omitempty"`
	Protocol   int       `json:"protocol"`
}

// Row is m's fleet_orchestrator row.
func (m EngineOrchestrator) Row() Orchestrator {
	return Orchestrator{Project: m.Project, Place: m.Place, Machine: m.Machine, Since: m.Since,
		HandedFrom: m.HandedFrom, Protocol: m.Protocol}
}
