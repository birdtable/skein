// Package observe is what a launcher that owns a session says of it, in
// skein's words. It imports nothing of skein's.
package observe

// An Observation is one reading of a session a launcher hosts.
type Observation struct {
	// State is one of internal/domain/state's words, as a plain string:
	// "starting", "working", "waiting on you", "idle", "done", "exited",
	// "stopped unexpectedly", "unknown" or "not started".
	State string `json:"state"`
	// Note is data, in the launcher's own words.
	Note string `json:"note,omitempty"`
	// Final is a reading after which the session changes no more.
	Final bool `json:"final,omitempty"`
}
