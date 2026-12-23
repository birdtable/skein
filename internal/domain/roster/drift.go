package roster

import "fmt"

// A Drift is one agent's config at its start against now.
type Drift struct {
	Started string   `json:"started"`
	Now     string   `json:"now"`
	Changes []Change `json:"changes"`
	// Unread says why the fields could not be compared: the started
	// config is not stored, or the agent no longer resolves.
	Unread string `json:"unread,omitempty"`
}

// Changed is whether the agent runs an older config.
func (d Drift) Changed() bool { return d.Started != "" && d.Now != "" && d.Started != d.Now }

// Fields are the changed fields' names, each with what it takes.
func (d Drift) Fields() []string {
	out := make([]string, 0, len(d.Changes))
	for _, c := range d.Changes {
		out = append(out, fmt.Sprintf("%s (%s)", c.Field, c.Applies))
	}
	return out
}
