package read

import (
	"fmt"
	"strings"

	api "github.com/birdtable/skein/internal/app/query/shape"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// slotsRead is Config.Stalled's answer for one request.
type slotsRead struct {
	slots  []spec.StalledSlot
	unread []spec.UnreadSlot
	why    string
}

// stalledSlots asks Config.Stalled once per request: a home and each of its
// projects read the same slots.
func (w *world) stalledSlots() slotsRead {
	w.slotsOnce.Do(func() {
		if w.r.cfg.Stalled != nil {
			s, u, why := w.r.cfg.Stalled(w.now)
			w.slots = slotsRead{slots: s, unread: u, why: why}
		}
	})
	return w.slots
}

// stalled adds to needs an item for each slot one of the project's agents
// holds with a stalled run, and to why the slots where they were not read
// (#396, V-9).
func (p *project) stalled(needs []api.NeedsYou, why []api.Unread) ([]api.NeedsYou, []api.Unread) {
	r := p.w.stalledSlots()
	if r.why != "" {
		why = append(why, unread("the job slots", api.FromMachine, r.why))
	}
	needs = append(needs, stalledNeeds(r.slots, p.f.Project)...)
	sortNeeds(needs)
	return needs, why
}

// slotsUnread is the strip's held slots whose holder was not read, and adds
// to unreadList why the slots were not read at all.
func (w *world) slotsUnread(unreadList *[]api.Unread) []api.UnreadSlot {
	r := w.stalledSlots()
	if r.why != "" {
		*unreadList = append(*unreadList, unread("the job slots", api.FromMachine, r.why))
	}
	out := make([]api.UnreadSlot, 0, len(r.unread))
	for _, u := range r.unread {
		out = append(out, api.UnreadSlot{Queue: u.Queue, Slot: u.Slot, Why: u.Why})
	}
	return out
}

// stalledNeeds is a Needs you item for each stalled slot of project's
// agents, or, where project is "", each held by a pid, which the home lists
// as this machine's.
func stalledNeeds(slots []spec.StalledSlot, project string) []api.NeedsYou {
	out := []api.NeedsYou{}
	for _, s := range slots {
		h := s.Holder
		if (project == "") != (h.Agent == "") || project != "" && h.Project != project {
			continue
		}
		n := api.NeedsYou{Project: project, Agent: h.Agent, Kind: string(contract.NeedStalled),
			Headline: fmt.Sprintf("%s's %s run has stalled", name(h), s.Queue), What: stalledWhat(s)}
		if h.Agent == "" {
			n.Title = h.Who()
		}
		if !h.Progress.IsZero() {
			at := h.Progress
			n.Since = &at
		}
		out = append(out, n)
	}
	return out
}

// stalledWhat says how long the run has been quiet, who waits behind it,
// three by name and the rest counted, and that nothing was ended. It
// repeats no clock time, which Since carries, and names no command to
// end it: that is the holder's or its lead's call.
func stalledWhat(s spec.StalledSlot) string {
	return fmt.Sprintf("No CPU time for %s. %s Nothing was ended: it or its lead decides.", s.QuietFor(), waitingWords(s))
}

// waitingWords names those waiting behind s, without the holder's own
// project before each name.
func waitingWords(s spec.StalledSlot) string {
	names := make([]string, 0, len(s.Waiters))
	for _, w := range s.Waiters {
		names = append(names, strings.TrimPrefix(w, s.Holder.Project+"/"))
	}
	switch {
	case len(names) == 0:
		return "Nothing waits behind it."
	case len(names) == 1:
		return names[0] + " waits behind it."
	case len(names) <= 3:
		return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1] + " wait behind it."
	}
	return strings.Join(names[:3], ", ") + fmt.Sprintf(" and %d more wait behind it.", len(names)-3)
}

// name is the holder as a headline says it: the agent, or its pid.
func name(h spec.SlotHolder) string {
	if h.Agent != "" {
		return h.Agent
	}
	return h.Who()
}
