package prune

import "time"

// waited keeps in w the agents queued on the disk floor this round, each at
// the round it was first seen queued there, now for one new to it, forgets
// the rest, and returns w and when the latest of them began to wait: zero
// where none waits. It is what keeps one wait from asking for a
// prune every round.
func waited(w map[string]time.Time, queued []string, now time.Time) (map[string]time.Time, time.Time) {
	if w == nil {
		w = map[string]time.Time{}
	}
	seen := make(map[string]bool, len(queued))
	for _, a := range queued {
		seen[a] = true
		if _, ok := w[a]; !ok {
			w[a] = now
		}
	}
	var latest time.Time
	for a, at := range w {
		if !seen[a] {
			delete(w, a)
			continue
		}
		if at.After(latest) {
			latest = at
		}
	}
	return w, latest
}

// asked is when the latest wait on the disk floor still waiting began, a
// start's (Queued, kept in Waits) or a job's (JobWait), and whose: zero
// where none waits. A job queue that can't be read asks for nothing, and the
// floor's own schedule still runs.
func (s Scheduled) asked() Wait {
	var w Wait
	if s.Waits != nil {
		*s.Waits, w.At = waited(*s.Waits, s.Queued, s.Now)
		w.By = "a start the round queued"
	}
	if s.JobWait != nil {
		if job, err := s.JobWait(s.Dirs); err == nil && job.After(w.At) {
			w = Wait{At: job, By: "a heavy run"}
		}
	}
	return w
}
